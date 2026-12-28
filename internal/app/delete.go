package app

import (
	"context"
	"fmt"

	"github.com/xZz404/SoloPanel/internal/config"
)

// DeleteInbound deletes a node unless routing still references its tag.
func (a *App) DeleteInbound(ctx context.Context, index int, restart bool) (ApplyResult, error) {
	cfg, err := a.LoadConfig()
	if err != nil {
		return ApplyResult{}, err
	}
	if index < 0 || index >= len(cfg.Inbounds) {
		return ApplyResult{}, fmt.Errorf("inbound %d не найден", index)
	}
	tag := cfg.Inbounds[index].Tag
	if routingReferences(cfg, "inboundTag", tag) {
		return ApplyResult{}, fmt.Errorf("inbound %q используется в routing; сначала удалите или измените правила", tag)
	}
	cfg.Inbounds = append(cfg.Inbounds[:index], cfg.Inbounds[index+1:]...)
	return a.ApplyConfig(ctx, cfg, restart)
}

// DeleteOutbound deletes a node unless routing still references its tag.
func (a *App) DeleteOutbound(ctx context.Context, index int, restart bool) (ApplyResult, error) {
	cfg, err := a.LoadConfig()
	if err != nil {
		return ApplyResult{}, err
	}
	if index < 0 || index >= len(cfg.Outbounds) {
		return ApplyResult{}, fmt.Errorf("outbound %d не найден", index)
	}
	tag := cfg.Outbounds[index].Tag
	if routingReferences(cfg, "outboundTag", tag) {
		return ApplyResult{}, fmt.Errorf("outbound %q используется в routing; сначала удалите или измените правила", tag)
	}
	cfg.Outbounds = append(cfg.Outbounds[:index], cfg.Outbounds[index+1:]...)
	return a.ApplyConfig(ctx, cfg, restart)
}

func routingReferences(cfg *config.Config, field, tag string) bool {
	if cfg.Routing == nil {
		return false
	}
	for _, rule := range cfg.Routing.Rules {
		value, ok := rule[field]
		if !ok {
			continue
		}
		switch typed := value.(type) {
		case string:
			if typed == tag {
				return true
			}
		case []any:
			for _, item := range typed {
				if text, ok := item.(string); ok && text == tag {
					return true
				}
			}
		case []string:
			for _, text := range typed {
				if text == tag {
					return true
				}
			}
		}
	}
	return false
}
