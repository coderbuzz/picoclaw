//go:build whatsapp_native

package whatsapp

import (
	"context"
	"testing"

	"go.mau.fi/whatsmeow/types"

	"github.com/sipeed/picoclaw/pkg/channels"
)

var _ channels.ReactionCapable = (*WhatsAppNativeChannel)(nil)

func TestAckReactionTarget(t *testing.T) {
	cases := map[string]bool{
		"628111@s.whatsapp.net": true,
		"12345@lid":             true,
		"1203630@g.us":          false,
		"status@broadcast":      false,
		"1203@newsletter":       false,
	}
	for s, want := range cases {
		jid, err := types.ParseJID(s)
		if err != nil {
			t.Fatalf("ParseJID(%q): %v", s, err)
		}
		if got := ackReactionTarget(jid); got != want {
			t.Errorf("ackReactionTarget(%q) = %v, want %v", s, got, want)
		}
	}
}

// Without a connected client the reaction is a no-op, never an error or a panic.
func TestReactToMessageDisconnected(t *testing.T) {
	undo, err := (&WhatsAppNativeChannel{}).ReactToMessage(context.Background(), "628111@s.whatsapp.net", "ABC")
	if err != nil {
		t.Fatalf("ReactToMessage() error = %v", err)
	}
	undo()
	undo()
}
