package app

import (
	"context"
	"sync"
	"sync/atomic"

	"github.com/baba983/vscroxy/internal/capture"
)

type rewriteTrial struct {
	id               int
	matched, unknown bool
	reason           string
	result           capture.RewriteResult
}

func unknownRewriteReason(reason string) bool {
	return reason == "body unavailable" || reason == "body too large"
}

func rewriteTrials(ctx context.Context, plan capture.Rewrite, flows []flow, secrets searchSecrets) []rewriteTrial {
	rows := make([]rewriteTrial, len(flows))
	var next atomic.Int64
	var group sync.WaitGroup
	for range min(4, len(flows)) {
		group.Go(func() {
			for ctx.Err() == nil {
				i := int(next.Add(1)) - 1
				if i >= len(flows) {
					return
				}
				f := flows[i]
				r := rewriteTrial{id: f.id, unknown: true}
				if f.status != 0 || !plan.NeedsResponse() {
					r.result = plan.Preview(previewExchange(f), secrets.rewriteDisplayValue)
					r.matched, r.unknown = r.result.Matched, false
					for _, c := range r.result.Changes {
						if unknownRewriteReason(c.Reason) {
							r.unknown, r.reason = true, c.Reason
							break
						}
					}
				}
				rows[i] = r
			}
		})
	}
	group.Wait()
	return rows
}
