package service

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/multi-agent-im/im-core/internal/domain"
)

// SendReviewTask 把评审/修订任务作为工作流信封送达指定员工（*V3Dispatcher 实现 ReviewTaskSender）。
// 与普通聊天不同：信封 context.review 携带完整文档全文 / 上一轮评审，供长文档评审使用。
func (d *V3Dispatcher) SendReviewTask(
	ctx context.Context,
	channelID string,
	emp *domain.Employee,
	prompt string,
	material map[string]any,
) error {
	if d == nil || d.sender == nil || emp == nil {
		return fmt.Errorf("review task sender not configured")
	}
	if emp.Placement == nil {
		return fmt.Errorf("employee %s has no placement", emp.ID)
	}
	info, err := d.store.GetChannelRoutingInfo(ctx, channelID)
	if err != nil {
		return err
	}
	if info == nil {
		return fmt.Errorf("channel %s not found", channelID)
	}
	settings, _ := d.store.GetChannelSettings(ctx, channelID)
	var ann domain.Announcement
	if settings != nil {
		ann = settings.Announcement
	}
	recent, _ := d.store.ListChannelMessages(ctx, channelID, d.recentLimit+1)
	synthetic := &domain.Message{
		ID:         uuid.NewString(),
		ChannelID:  channelID,
		SenderID:   reviewSystemSenderID,
		SenderType: "system",
		SenderName: "评审工作流",
		Content:    prompt,
		CreatedAt:  time.Now(),
	}
	env := BuildDispatchEnvelope(EnvelopeOptions{
		Message: synthetic, ChannelType: info.Type, Target: emp, OwnerID: info.OwnerID,
		Reason: RouteReason("workflow"), Announcement: ann, Recent: recent, Limit: d.recentLimit,
	})
	if material != nil {
		if ctxMap, ok := env["context"].(map[string]any); ok {
			ctxMap["review"] = material
		}
	}
	return d.sender.Send(ctx, platformAdapterName(emp.Platform), placementToMap(emp.Placement, emp), env)
}
