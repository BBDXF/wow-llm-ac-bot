// Package botctl runs playerbots commands on a named bot through the
// worldserver, either by writing to its console FIFO (one-click image) or by
// SOAP. Only fixed command strings built by the caller are ever sent; the bot
// name is validated here so nothing else can be injected.
package botctl

import (
	"context"
	"fmt"
	"os"

	"github.com/BBDXF/wow-llm-ac-bot/internal/botnames"
)

// Runner executes one playerbots command ("follow", "nc +grind", ...) on a bot.
type Runner interface {
	Exec(ctx context.Context, botName, command string) error
}

func line(botName, command string) (string, error) {
	// Same rules as the rename page (letters or Chinese + allowed separators);
	// rejects spaces, digits and punctuation so nothing else can be injected.
	if !botnames.Valid(botName) {
		return "", fmt.Errorf("refusing bot name %q", botName)
	}
	return fmt.Sprintf("playerbots exec %s %s", botName, command), nil
}

// Console writes to worldserver's console FIFO.
type Console struct{ Path string }

func (c Console) Exec(ctx context.Context, botName, command string) error {
	l, err := line(botName, command)
	if err != nil {
		return err
	}
	return c.Run(ctx, l)
}

// Run writes one raw console line (callers pass only fixed text).
func (c Console) Run(ctx context.Context, l string) error {
	done := make(chan error, 1)
	go func() { done <- os.WriteFile(c.Path, []byte(l+"\n"), 0o644) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// SOAPExec sends the command through a SOAP client (leading dot form).
type SOAPExec struct {
	Client interface {
		ExecuteCommand(ctx context.Context, command string) (string, error)
	}
}

func (s SOAPExec) Exec(ctx context.Context, botName, command string) error {
	l, err := line(botName, command)
	if err != nil {
		return err
	}
	_, err = s.Client.ExecuteCommand(ctx, "."+l)
	return err
}
