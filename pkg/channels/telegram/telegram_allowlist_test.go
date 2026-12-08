package telegram

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mymmrac/telego"
	ta "github.com/mymmrac/telego/telegoapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/config"
)

func newAllowlistTestChannel(
	t *testing.T,
	allowFrom []string,
	tgCfg *config.TelegramSettings,
	mentionOnly bool,
) (*TelegramChannel, *bus.MessageBus) {
	t.Helper()

	messageBus := bus.NewMessageBus()
	base := channels.NewBaseChannel("telegram_test", tgCfg, messageBus, allowFrom,
		channels.WithGroupTrigger(config.GroupTriggerConfig{MentionOnly: mentionOnly}),
	)
	ch := &TelegramChannel{
		BaseChannel: base,
		bot:         newTestTelegramBot(t, "samplebot"),
		bc: &config.Channel{
			Type:         config.ChannelTelegram,
			Enabled:      true,
			AllowFrom:    allowFrom,
			GroupTrigger: config.GroupTriggerConfig{MentionOnly: mentionOnly},
		},
		tgCfg:   tgCfg,
		chatIDs: make(map[string]int64),
		ctx:     context.Background(),
	}
	return ch, messageBus
}

func assertInboundForwarded(t *testing.T, messageBus *bus.MessageBus, wantForwarded bool) {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	select {
	case <-ctx.Done():
		if wantForwarded {
			t.Fatal("timed out waiting for expected inbound message")
		}
	case inbound := <-messageBus.InboundChan():
		if !wantForwarded {
			t.Fatalf("unexpected inbound message forwarded: %#v", inbound)
		}
	}
}

func TestHandleMessage_DMAllowFrom_BlocksStrangerDMAllowsOwnerAndMentionedGroup(t *testing.T) {
	tgCfg := &config.TelegramSettings{
		DMAllowFrom: []string{"100000001"},
	}
	ch, messageBus := newAllowlistTestChannel(t, []string{"*"}, tgCfg, true)

	// 1. Private DM from owner -> allowed
	require.NoError(t, ch.handleMessage(context.Background(), &telego.Message{
		MessageID: 1,
		Chat:      telego.Chat{ID: 100000001, Type: "private"},
		From:      &telego.User{ID: 100000001, FirstName: "Owner", Username: "owner"},
		Text:      "hi bot",
	}))
	assertInboundForwarded(t, messageBus, true)

	// 2. Private DM from stranger -> dropped silently, chatIDs not recorded
	require.NoError(t, ch.handleMessage(context.Background(), &telego.Message{
		MessageID: 2,
		Chat:      telego.Chat{ID: 200000002, Type: "private"},
		From:      &telego.User{ID: 200000002, FirstName: "Stranger", Username: "stranger"},
		Text:      "hello in dm",
	}))
	assertInboundForwarded(t, messageBus, false)
	ch.chatIDsMu.Lock()
	_, recorded := ch.chatIDs["200000002"]
	ch.chatIDsMu.Unlock()
	assert.False(t, recorded, "rejected DM sender should not be recorded in chatIDs")

	// 3. Group message from stranger WITHOUT mention -> dropped by mention_only
	require.NoError(t, ch.handleMessage(context.Background(), &telego.Message{
		MessageID: 3,
		Chat:      telego.Chat{ID: -1000000000001, Type: "supergroup"},
		From:      &telego.User{ID: 200000002, FirstName: "Stranger"},
		Text:      "chatting in group",
	}))
	assertInboundForwarded(t, messageBus, false)

	// 4. Group message from stranger WITH mention -> allowed
	require.NoError(t, ch.handleMessage(context.Background(), &telego.Message{
		MessageID: 4,
		Chat:      telego.Chat{ID: -1000000000001, Type: "supergroup"},
		From:      &telego.User{ID: 200000002, FirstName: "Stranger"},
		Text:      "@samplebot help",
		Entities: []telego.MessageEntity{{
			Type:   telego.EntityTypeMention,
			Offset: 0,
			Length: len("@samplebot"),
		}},
	}))
	assertInboundForwarded(t, messageBus, true)
}

func TestHandleMessage_DMAllowFrom_SkipsAttachmentDownloadForRejectedDM(t *testing.T) {
	var apiCalls atomic.Int32
	bot, err := telego.NewBot("123456:"+strings.Repeat("a", 35),
		telego.WithAPICaller(&stubCaller{
			callFn: func(ctx context.Context, url string, data *ta.RequestData) (*ta.Response, error) {
				apiCalls.Add(1)
				return successResponse(t), nil
			},
		}),
		telego.WithDiscardLogger(),
	)
	require.NoError(t, err)

	messageBus := bus.NewMessageBus()
	tgCfg := &config.TelegramSettings{
		DMAllowFrom: []string{"100000001"},
	}
	ch := &TelegramChannel{
		BaseChannel: channels.NewBaseChannel("telegram_test", tgCfg, messageBus, []string{"*"}),
		bot:         bot,
		bc:          &config.Channel{Type: config.ChannelTelegram, Enabled: true, AllowFrom: []string{"*"}},
		tgCfg:       tgCfg,
		chatIDs:     make(map[string]int64),
		ctx:         context.Background(),
	}

	require.NoError(t, ch.handleMessage(context.Background(), &telego.Message{
		MessageID: 10,
		Chat:      telego.Chat{ID: 200000002, Type: "private"},
		From:      &telego.User{ID: 200000002, FirstName: "Stranger"},
		Document:  &telego.Document{FileID: "file-1", FileName: "doc.pdf"},
	}))
	assertInboundForwarded(t, messageBus, false)
	assert.Zero(t, apiCalls.Load(), "rejected DM must not call Telegram API to download attachments")
}

func TestTelegramDMAllowed_Formats(t *testing.T) {
	sender := bus.SenderInfo{
		Platform:    "telegram",
		PlatformID:  "100000001",
		CanonicalID: "telegram:100000001",
		Username:    "alice",
	}

	assert.True(t, telegramDMAllowed(sender, []string{"100000001"}))
	assert.True(t, telegramDMAllowed(sender, []string{"telegram:100000001"}))
	assert.True(t, telegramDMAllowed(sender, []string{"@alice"}))
	assert.True(t, telegramDMAllowed(sender, []string{"*"}))
	assert.False(t, telegramDMAllowed(sender, []string{"999999999"}))
	assert.False(t, telegramDMAllowed(sender, []string{""}))
}

func TestHandleMessage_GroupPolicy(t *testing.T) {
	tests := []struct {
		name           string
		groupPolicy    string
		groupAllowFrom []string
		chatID         int64
		wantGroup      bool
	}{
		{
			name:        "empty policy defaults to open",
			groupPolicy: "",
			chatID:      -1000000000001,
			wantGroup:   true,
		},
		{
			name:        "open policy allows all groups",
			groupPolicy: "open",
			chatID:      -1000000000001,
			wantGroup:   true,
		},
		{
			name:           "allowlist allows listed chat id",
			groupPolicy:    "allowlist",
			groupAllowFrom: []string{"-1000000000001"},
			chatID:         -1000000000001,
			wantGroup:      true,
		},
		{
			name:           "allowlist allows telegram prefixed chat id",
			groupPolicy:    "allowlist",
			groupAllowFrom: []string{"telegram:-1000000000001"},
			chatID:         -1000000000001,
			wantGroup:      true,
		},
		{
			name:           "allowlist blocks unlisted group",
			groupPolicy:    "allowlist",
			groupAllowFrom: []string{"-1000000000001"},
			chatID:         -1000000000002,
			wantGroup:      false,
		},
		{
			name:        "disabled blocks all groups",
			groupPolicy: "disabled",
			chatID:      -1000000000001,
			wantGroup:   false,
		},
		{
			name:        "unknown policy fails closed",
			groupPolicy: "bogus",
			chatID:      -1000000000001,
			wantGroup:   false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tgCfg := &config.TelegramSettings{
				GroupPolicy:    tc.groupPolicy,
				GroupAllowFrom: tc.groupAllowFrom,
				DMAllowFrom:    []string{"100000001"},
			}
			ch, messageBus := newAllowlistTestChannel(t, []string{"*"}, tgCfg, false)

			require.NoError(t, ch.handleMessage(context.Background(), &telego.Message{
				MessageID: 1,
				Chat:      telego.Chat{ID: tc.chatID, Type: "supergroup"},
				From:      &telego.User{ID: 200000002, FirstName: "Member"},
				Text:      "hello group",
			}))
			assertInboundForwarded(t, messageBus, tc.wantGroup)

			// Private DM from dm_allow_from owner must remain unaffected by group_policy.
			require.NoError(t, ch.handleMessage(context.Background(), &telego.Message{
				MessageID: 2,
				Chat:      telego.Chat{ID: 100000001, Type: "private"},
				From:      &telego.User{ID: 100000001, FirstName: "Owner"},
				Text:      "hello dm",
			}))
			assertInboundForwarded(t, messageBus, true)
		})
	}
}
