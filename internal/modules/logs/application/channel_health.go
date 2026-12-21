package application

import (
	logsdto "mfncanvas/internal/modules/logs/dto"
	"time"

	logsrepository "mfncanvas/internal/modules/logs/repository"
)

// ChannelHealthSample 是渠道模型健康统计需要的单条调用样本投影。
type ChannelHealthSample struct {
	ChannelID  string
	Model      string
	CreatedAt  time.Time
	DurationMs int64
	Error      string
	ErrorCode  string
	Succeeded  bool
}

// ChannelHealthSamples 读取渠道调用健康样本，并返回是否触碰读取上限。
func (svc Service) ChannelHealthSamples(from, to time.Time, channelIDs []string) ([]ChannelHealthSample, bool, error) {
	rows, err := logsrepository.NewStore(svc.store).AdminModelHealthLogs(logsdto.AdminModelHealthLogFilter{
		From: from, To: to, ChannelIDs: channelIDs, Limit: logsrepository.AdminModelHealthLogLimit,
	})
	if err != nil {
		return nil, false, err
	}
	out := make([]ChannelHealthSample, 0, len(rows))
	for _, item := range rows {
		out = append(out, ChannelHealthSample{
			ChannelID: item.ChannelID, Model: item.Model, CreatedAt: item.CreatedAt,
			DurationMs: item.DurationMs, Error: item.Error, ErrorCode: item.ErrorCode,
			Succeeded: item.Status == "succeeded",
		})
	}
	return out, len(rows) >= logsrepository.AdminModelHealthLogLimit, nil
}
