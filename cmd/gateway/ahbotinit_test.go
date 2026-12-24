package main

import (
	"encoding/hex"
	"testing"
)

func TestSRP6Verifier(t *testing.T) {
	// Expected value computed independently:
	//   N = 894B645E...9BB7, g = 7, salt = 00..1f,
	//   x = SHA1(salt || SHA1("AHBOT:TESTPASS123"))
	//   v = 7^x mod N
	salt, err := hex.DecodeString("000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
	if err != nil {
		t.Fatal(err)
	}
	const want = "1348fb0d21537071d73871950930ee1d57fa1481c8abe2346e2cbe63a02c865a"
	for _, tc := range [][2]string{{"AHBOT", "TESTPASS123"}, {"ahbot", "testpass123"}} {
		got := hex.EncodeToString(srp6Verifier(salt, tc[0], tc[1]))
		if got != want {
			t.Errorf("srp6Verifier(%q, %q) = %s, want %s", tc[0], tc[1], got, want)
		}
	}
}

func TestRandomAHBotPassword(t *testing.T) {
	a, err := randomAHBotPassword()
	if err != nil {
		t.Fatal(err)
	}
	b, err := randomAHBotPassword()
	if err != nil {
		t.Fatal(err)
	}
	if len(a) != 16 {
		t.Fatalf("password length = %d, want 16", len(a))
	}
	if a == b {
		t.Fatalf("two generated passwords are equal: %q", a)
	}
}
