package telegram

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mymmrac/telego"
	ta "github.com/mymmrac/telego/telegoapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/config"
)

func TestGroupAllowStore_PersistAcrossReload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "telegram", "bot_groups.json")
	store := newGroupAllowStore(path)

	assert.False(t, store.Has(-1000000000001))

	added, err := store.Add(-1000000000001)
	require.NoError(t, err)
	assert.True(t, added)
	assert.True(t, store.Has(-1000000000001))

	// Duplicate Add is a no-op.
	added, err = store.Add(-1000000000001)
	require.NoError(t, err)
	assert.False(t, added)

	// Reload from disk.
	reloaded := newGroupAllowStore(path)
	assert.True(t, reloaded.Has(-1000000000001))

	removed, err := reloaded.Remove(-1000000000001)
	require.NoError(t, err)
	assert.True(t, removed)
	assert.False(t, reloaded.Has(-1000000000001))

	reloaded2 := newGroupAllowStore(path)
	assert.False(t, reloaded2.Has(-1000000000001))
}

func newGroupControlTestChannel(
	t *testing.T,
	storePath string,
	tgCfg *config.TelegramSettings,
) (*TelegramChannel, *bus.MessageBus, *[]string) {
	t.Helper()

	var sentReplies []string
	caller := &stubCaller{
		callFn: func(ctx context.Context, url string, data *ta.RequestData) (*ta.Response, error) {
			if strings.HasSuffix(url, "/getMe") {
				return &ta.Response{
					Ok:     true,
					Result: []byte(`{"id":1,"is_bot":true,"first_name":"bot","username":"samplebot"}`),
				}, nil
			}
			if strings.HasSuffix(url, "/sendMessage") {
				var payload map[string]any
				if data != nil && len(data.BodyRaw) > 0 {
					_ = json.Unmarshal(data.BodyRaw, &payload)
				}
				if txt, ok := payload["text"].(string); ok {
					sentReplies = append(sentReplies, txt)
				}
				return &ta.Response{
					Ok:     true,
					Result: []byte(`{"message_id":99,"chat":{"id":-1000000000001,"type":"supergroup"}}`),
				}, nil
			}
			return successResponse(t), nil
		},
	}

	bot, err := telego.NewBot("123456:"+strings.Repeat("a", 35),
		telego.WithAPICaller(caller),
		telego.WithDiscardLogger(),
	)
	require.NoError(t, err)

	messageBus := bus.NewMessageBus()
	allowFrom := []string{"*"}
	base := channels.NewBaseChannel("telegram_test", tgCfg, messageBus, allowFrom,
		channels.WithGroupTrigger(config.GroupTriggerConfig{MentionOnly: true}),
	)
	ch := &TelegramChannel{
		BaseChannel: base,
		bot:         bot,
		bc: &config.Channel{
			Type:         config.ChannelTelegram,
			Enabled:      true,
			AllowFrom:    allowFrom,
			GroupTrigger: config.GroupTriggerConfig{MentionOnly: true},
		},
		tgCfg:           tgCfg,
		chatIDs:         make(map[string]int64),
		ctx:             context.Background(),
		groupAllowStore: newGroupAllowStore(storePath),
	}
	return ch, messageBus, &sentReplies
}

func TestHandleMessage_GroupActivateAndDeactivateCommand(t *testing.T) {
	storePath := filepath.Join(t.TempDir(), "telegram_groups.json")
	tgCfg := &config.TelegramSettings{
		DMAllowFrom: []string{"100000001"},
		GroupPolicy: "allowlist",
	}
	ch, messageBus, sentReplies := newGroupControlTestChannel(t, storePath, tgCfg)

	const groupID int64 = -1000000000001

	mentionMsg := func(msgID int, userID int64) *telego.Message {
		return &telego.Message{
			MessageID: msgID,
			Chat:      telego.Chat{ID: groupID, Type: "supergroup"},
			From:      &telego.User{ID: userID, FirstName: "Stranger"},
			Text:      "@samplebot halo",
			Entities: []telego.MessageEntity{{
				Type:   telego.EntityTypeMention,
				Offset: 0,
				Length: len("@samplebot"),
			}},
		}
	}

	// 1. Before activation: stranger mention is blocked.
	require.NoError(t, ch.handleMessage(context.Background(), mentionMsg(1, 200000002)))
	assertInboundForwarded(t, messageBus, false)

	// 2. Stranger tries /aktifkan -> ignored silently, group remains blocked.
	require.NoError(t, ch.handleMessage(context.Background(), &telego.Message{
		MessageID: 2,
		Chat:      telego.Chat{ID: groupID, Type: "supergroup"},
		From:      &telego.User{ID: 200000002, FirstName: "Stranger"},
		Text:      "/aktifkan",
	}))
	assertInboundForwarded(t, messageBus, false)
	assert.Empty(t, *sentReplies)
	assert.False(t, ch.groupAllowStore.Has(groupID))

	// 3. Owner sends /aktifkan@otherbot -> ignored.
	require.NoError(t, ch.handleMessage(context.Background(), &telego.Message{
		MessageID: 3,
		Chat:      telego.Chat{ID: groupID, Type: "supergroup"},
		From:      &telego.User{ID: 100000001, FirstName: "Owner"},
		Text:      "/aktifkan@otherbot",
	}))
	assertInboundForwarded(t, messageBus, false)
	assert.Empty(t, *sentReplies)
	assert.False(t, ch.groupAllowStore.Has(groupID))

	// 4. Owner sends /aktifkan@samplebot -> group activated immediately, confirmation sent, not forwarded to LLM.
	require.NoError(t, ch.handleMessage(context.Background(), &telego.Message{
		MessageID: 4,
		Chat:      telego.Chat{ID: groupID, Type: "supergroup"},
		From:      &telego.User{ID: 100000001, FirstName: "Owner"},
		Text:      "/aktifkan@samplebot",
	}))
	assertInboundForwarded(t, messageBus, false)
	require.Len(t, *sentReplies, 1)
	assert.Contains(t, (*sentReplies)[0], "-1000000000001")
	assert.True(t, ch.groupAllowStore.Has(groupID))

	// 5. Now stranger mention in that group IS forwarded.
	require.NoError(t, ch.handleMessage(context.Background(), mentionMsg(5, 200000002)))
	assertInboundForwarded(t, messageBus, true)

	// 6. Owner sends /nonaktifkan -> group deactivated, subsequent mention blocked.
	require.NoError(t, ch.handleMessage(context.Background(), &telego.Message{
		MessageID: 6,
		Chat:      telego.Chat{ID: groupID, Type: "supergroup"},
		From:      &telego.User{ID: 100000001, FirstName: "Owner"},
		Text:      "/nonaktifkan",
	}))
	assertInboundForwarded(t, messageBus, false)
	require.Len(t, *sentReplies, 2)
	assert.Contains(t, (*sentReplies)[1], "dinonaktifkan")
	assert.False(t, ch.groupAllowStore.Has(groupID))

	require.NoError(t, ch.handleMessage(context.Background(), mentionMsg(7, 200000002)))
	assertInboundForwarded(t, messageBus, false)
}
