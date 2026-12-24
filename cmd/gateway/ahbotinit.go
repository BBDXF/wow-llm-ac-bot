package main

import (
	"context"
	"crypto/rand"
	"crypto/sha1"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"math/big"
	"os"
	"strings"

	_ "github.com/go-sql-driver/mysql"

	"github.com/BBDXF/wow-llm-ac-bot/internal/config"
	"github.com/BBDXF/wow-llm-ac-bot/internal/worlddb"
)

// The auction-house bot (mod-ah-bot-plus) needs a dedicated account and a
// character that is not a playerbots bot. This command is run by the
// one-click image entrypoint BEFORE worldserver starts, while only MySQL is
// running:
//
//   - AzerothCore's characters.guid is NOT AUTO_INCREMENT (normal character
//     creation asks ObjectMgr::GetGenerator<HighGuid::Player>().Generate(),
//     seeded at startup from max(characters.guid, character_achievement.guid)
//   - 1). Inserting the character before worldserver starts lets the normal
//     guid sequence pick it up, instead of pinning a high guid that would
//     push every later new character past it.
//   - Creating the account with SQL means hashing the password with AC's
//     SRP6 verifier; keeping that here (Go crypto/sha1 + math/big) avoids
//     hand-rolled arithmetic in shell.
//
// It is idempotent: if the AHBOT account and/or its character already exist,
// it only reports the character's guid (one per line on stdout).
func runAHBotInit() int {
	dsn := os.Getenv("WOW_LLM_DB_DSN")
	if dsn == "" {
		cfg := config.Default()
		config.ApplyEnv(&cfg)
		dsn = cfg.Database.ResolvedDSN()
	}
	if dsn == "" {
		log.Println("init-ahbot: no database DSN (set WOW_LLM_DB_DSN)")
		return 1
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		log.Printf("init-ahbot: %v", err)
		return 1
	}
	defer db.Close()
	ctx := context.Background()
	if err := db.PingContext(ctx); err != nil {
		log.Printf("init-ahbot: database not reachable: %v", err)
		return 1
	}
	guid, err := ensureAHBot(ctx, db)
	if err != nil {
		log.Printf("init-ahbot: %v", err)
		return 1
	}
	if guid == 0 {
		log.Printf("init-ahbot: AHBOT character has invalid guid 0")
		return 1
	}
	fmt.Println(guid)
	return 0
}

const ahbotCharacterName = "Ahbot"

// AzerothCore SRP6 group parameters (src/common/Cryptography/Authentication/SRP6.cpp).
var srp6N = func() *big.Int {
	n, ok := new(big.Int).SetString("894B645E89E1535BBDAD5B8B290650530801B18EBFBF5E8FAB3C82872A3E9BB7", 16)
	if !ok {
		panic("invalid SRP6 modulus")
	}
	return n
}()

// srp6Verifier computes the auth.account verifier exactly like AzerothCore's
// SRP6::CalculateVerifier after Utf8ToUpperOnlyLatin on username/password:
//
//	v = g ^ SHA1(salt || SHA1(UPPER(username) || ":" || UPPER(password))) mod N
//
// with g = 7; the result is the 32-byte big-endian verifier.
func srp6Verifier(salt []byte, username, password string) []byte {
	inner := sha1.Sum([]byte(strings.ToUpper(username) + ":" + strings.ToUpper(password)))
	h := sha1.New()
	h.Write(salt)
	h.Write(inner[:])
	x := new(big.Int).SetBytes(h.Sum(nil))
	v := new(big.Int).Exp(big.NewInt(7), x, srp6N)
	out := make([]byte, 32)
	b := v.Bytes()
	copy(out[len(out)-len(b):], b)
	return out
}

func randomAHBotPassword() (string, error) {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	for i := range buf {
		buf[i] = alphabet[int(buf[i])%len(alphabet)]
	}
	return string(buf), nil
}

// ensureAHBot creates the AHBOT account (if missing) and its Ahbot character
// (if missing), returning the character's guid. It must run while worldserver
// is stopped so the guid computed here is also the next one worldserver's
// guid generator starts from.
func ensureAHBot(ctx context.Context, db *sql.DB) (uint32, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	var acc uint32
	err = tx.QueryRowContext(ctx,
		`SELECT id FROM acore_auth.account WHERE username = ?`, worlddb.AHBotAccount).Scan(&acc)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		salt := make([]byte, 32)
		if _, err := rand.Read(salt); err != nil {
			return 0, err
		}
		pass, err := randomAHBotPassword()
		if err != nil {
			return 0, err
		}
		verifier := srp6Verifier(salt, worlddb.AHBotAccount, pass)
		res, err := tx.ExecContext(ctx,
			`INSERT INTO acore_auth.account (username, salt, verifier, expansion, email, reg_mail, joindate)
			 VALUES (?, ?, ?, 2, '', '', NOW())`,
			worlddb.AHBotAccount, salt, verifier)
		if err != nil {
			return 0, fmt.Errorf("inserting AHBOT account: %w", err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			return 0, err
		}
		acc = uint32(id)
		// Same row AccountMgr::CreateAccount inserts (LOGIN_INS_REALM_CHARACTERS_INIT).
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO acore_auth.realmcharacters (realmid, acctid, numchars)
			 SELECT rl.id, ?, 0 FROM acore_auth.realmlist rl
			 LEFT JOIN acore_auth.realmcharacters rc ON rc.acctid = ? AND rc.realmid = rl.id
			 WHERE rc.acctid IS NULL`, acc, acc); err != nil {
			return 0, fmt.Errorf("inserting realmcharacters row: %w", err)
		}
	case err != nil:
		return 0, err
	}

	var guid uint64
	err = tx.QueryRowContext(ctx,
		`SELECT guid FROM acore_characters.characters WHERE account = ? ORDER BY guid LIMIT 1`, acc).Scan(&guid)
	if err == nil {
		if err := tx.Commit(); err != nil {
			return 0, err
		}
		return uint32(guid), nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}

	// Same formula as ObjectMgr::SetHighestGuids for HighGuid::Player.
	var next uint64
	if err := tx.QueryRowContext(ctx,
		`SELECT GREATEST(
			COALESCE((SELECT MAX(guid) FROM acore_characters.characters), 0),
			COALESCE((SELECT MAX(guid) FROM acore_characters.character_achievement), 0)
		 ) + 1`).Scan(&next); err != nil {
		return 0, fmt.Errorf("computing next character guid: %w", err)
	}
	if next == 0 || next > 0xFFFFFFFF-2 {
		return 0, fmt.Errorf("next character guid %d is out of range", next)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO acore_characters.characters (guid, account, name, race, class, gender, level, taximask, innTriggerId)
		 VALUES (?, ?, ?, 1, 1, 0, 1, '', 0)`,
		next, acc, ahbotCharacterName); err != nil {
		return 0, fmt.Errorf("inserting Ahbot character: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return uint32(next), nil
}
