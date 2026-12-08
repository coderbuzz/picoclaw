package telegram

import (
	"path/filepath"

	"github.com/sipeed/picoclaw/pkg/bus"
	"github.com/sipeed/picoclaw/pkg/channels"
	"github.com/sipeed/picoclaw/pkg/config"
)

func init() {
	channels.RegisterFactory(
		config.ChannelTelegram,
		func(channelName, channelType string, cfg *config.Config, b *bus.MessageBus) (channels.Channel, error) {
			bc := cfg.Channels[channelName]
			decoded, err := bc.GetDecoded()
			if err != nil {
				return nil, err
			}
			c, ok := decoded.(*config.TelegramSettings)
			if !ok {
				return nil, channels.ErrSendFailed
			}
			ch, err := NewTelegramChannel(bc, c, b)
			if err != nil {
				return nil, err
			}
			if ws := cfg.WorkspacePath(); ws != "" {
				ch.SetGroupAllowStorePath(filepath.Join(ws, "telegram", channelName+"_groups.json"))
			}
			return ch, nil
		},
	)
}
