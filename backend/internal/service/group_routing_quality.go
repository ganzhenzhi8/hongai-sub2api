package service

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// First release: bounded in-process, two-minute model-level observations.
// This is preferential routing, NOT a distributed circuit breaker. Restart
// starts a neutral warm-up; existing upstream cooldown gates still apply.
type groupRoutingQualityKey struct {
	accountID int64
	model     string
}
type groupRoutingQualityBucket struct {
	tick                            int64
	calls, failures, latencySamples int
	latencyTotal                    float64
}
type groupRoutingQualityEntry struct {
	buckets             [12]groupRoutingQualityBucket
	lastSeen            time.Time
	consecutiveFailures int
}
type groupRoutingQualityStore struct {
	mu         sync.Mutex
	entries    map[groupRoutingQualityKey]*groupRoutingQualityEntry
	selections atomic.Uint64
}
type groupRoutingQualitySnapshot struct {
	Samples             int
	FailureRate         float64
	MeanTTFT            float64
	LatencySamples      int
	ConsecutiveFailures int
}

func qualityModelKey(model string) string { return strings.ToLower(strings.TrimSpace(model)) }
func (q *groupRoutingQualityStore) report(accountID int64, model string, success bool, ttft *int, now time.Time) {
	model = qualityModelKey(model)
	if accountID <= 0 || model == "" {
		return
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.entries == nil {
		q.entries = make(map[groupRoutingQualityKey]*groupRoutingQualityEntry)
	}
	key := groupRoutingQualityKey{accountID, model}
	entry := q.entries[key]
	if entry == nil {
		if len(q.entries) >= 4096 {
			var oldest groupRoutingQualityKey
			var at time.Time
			for k, e := range q.entries {
				if at.IsZero() || e.lastSeen.Before(at) {
					oldest = k
					at = e.lastSeen
				}
			}
			delete(q.entries, oldest)
		}
		entry = &groupRoutingQualityEntry{}
		q.entries[key] = entry
	}
	if now.Sub(entry.lastSeen) > 2*time.Minute {
		entry.consecutiveFailures = 0
	}
	entry.lastSeen = now
	tick := now.Unix() / 10
	b := &entry.buckets[tick%12]
	if b.tick != tick {
		*b = groupRoutingQualityBucket{tick: tick}
	}
	b.calls++
	if !success {
		b.failures++
		entry.consecutiveFailures++
	} else {
		entry.consecutiveFailures = 0
	}
	if success && ttft != nil && *ttft > 0 {
		b.latencySamples++
		b.latencyTotal += float64(*ttft)
	}
}
func (q *groupRoutingQualityStore) snapshot(accountID int64, model string, now time.Time) groupRoutingQualitySnapshot {
	q.mu.Lock()
	defer q.mu.Unlock()
	e := q.entries[groupRoutingQualityKey{accountID, qualityModelKey(model)}]
	r := groupRoutingQualitySnapshot{}
	if e == nil || now.Sub(e.lastSeen) > 2*time.Minute {
		return r
	}
	tick := now.Unix() / 10
	for _, b := range e.buckets {
		if b.tick > tick || b.tick <= tick-12 {
			continue
		}
		r.Samples += b.calls
		r.FailureRate += float64(b.failures)
		r.LatencySamples += b.latencySamples
		r.MeanTTFT += b.latencyTotal
	}
	if r.Samples > 0 {
		r.FailureRate /= float64(r.Samples)
	}
	if r.LatencySamples > 0 {
		r.MeanTTFT /= float64(r.LatencySamples)
	}
	r.ConsecutiveFailures = e.consecutiveFailures
	return r
}

// Exclude client mistakes/cancellation and failures explicitly scoped to a
// request. Provider 5xx/429 is useful evidence for this account+model, even if
// the original account-wide breaker deliberately doesn't punish that account.
func shouldRecordGroupRoutingFailure(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var f *UpstreamFailoverError
	if errors.As(err, &f) {
		return f.Scope != GatewayFailureScopeRequest && !f.RequestScopedTransient && (f.StatusCode == 429 || (f.StatusCode >= 500 && f.StatusCode <= 599))
	}
	return false
}

func (s *OpenAIGatewayService) groupRoutingPolicyForRequest(ctx context.Context, req OpenAIAccountScheduleRequest) (*GroupRoutingPolicy, error) {
	if req.GroupID == nil || req.Platform != PlatformOpenAI || req.RequiredImageCapability != "" || req.RequireCompact || req.DisableStickyEscape || req.GuardianParentAccountID > 0 {
		return nil, nil
	}
	switch req.RequiredCapability {
	case "", OpenAIEndpointCapabilityChatCompletions, OpenAIEndpointCapabilityResponses:
	default:
		return nil, nil
	}
	if s == nil || s.rateLimitService == nil || s.rateLimitService.settingService == nil {
		return nil, nil
	}
	p, err := s.rateLimitService.settingService.runtimeGroupRoutingPolicy(ctx, *req.GroupID)
	if err != nil {
		return nil, err
	}
	if p.Mode == "original" {
		return nil, nil
	}
	return &p, nil
}

type groupRoutingRank struct {
	candidate openAIAccountCandidateScore
	quality   groupRoutingQualitySnapshot
	score     float64
	degraded  bool
}

// Returns only already-authorized candidates. A known-degraded candidate is
// last-resort capacity, not silently disabled. All existing acquire/recheck
// functions and per-user admission restrictions remain in force.
func (s *defaultOpenAIAccountScheduler) groupRoutingOrder(req OpenAIAccountScheduleRequest, plan openAIAccountLoadPlan) []openAIAccountCandidateScore {
	if req.routingPolicy == nil || s.stats == nil || len(plan.candidates) == 0 {
		return nil
	}
	now := time.Now()
	ranked := make([]groupRoutingRank, 0, len(plan.candidates))
	accounts := make([]*Account, 0, len(plan.candidates))
	for _, c := range plan.candidates {
		accounts = append(accounts, c.account)
	}
	costs := map[int64]float64{}
	if req.routingPolicy.Strategy == "cost_balanced" && req.UseUpstreamTokenCost {
		costs = openAIUpstreamCostFactors(accounts, now, s.service.openAIOAuthSchedulingRateMultiplier(context.Background()))
	}
	for _, c := range plan.candidates {
		q := s.stats.routingQuality.snapshot(c.account.ID, canonicalOpenAIAccountSchedulingModel(c.account, req.RequestedModel), now)
		// Bayesian shrinkage prevents one lucky request from being treated as
		// proven reliability. No samples is neutral, never perfect health.
		reliability := (float64(q.Samples)*(1-q.FailureRate) + 5) / (float64(q.Samples) + 10)
		latency := 0.5
		if q.LatencySamples >= 5 {
			latency = 1 / (1 + q.MeanTTFT/5000)
		}
		load, queue := 0.5, 0.5
		if c.loadInfo != nil {
			load = 1 - clamp01(float64(c.loadInfo.LoadRate)/100)
			queue = 1 / (1 + float64(c.loadInfo.WaitingCount))
		}
		score := 8*reliability + latency + load + 0.5*queue
		switch req.routingPolicy.Strategy {
		case "latency":
			score = 4*reliability + 6*latency + load + 0.5*queue
		case "cost_balanced":
			cost := 0.5
			if f, ok := costs[c.account.ID]; ok {
				cost = f
			}
			score = 6*reliability + latency + load + 0.5*queue + 2*cost
		}
		// Only a small, bounded affinity bonus. No unconditional top-K pin.
		if c.account.ID == req.StickyAccountID || (req.PreviousResponseCanMove && c.account.ID == req.StickyPreviousAccountID) {
			score += 0.2
		}
		degraded := q.ConsecutiveFailures >= 3 || (q.Samples >= 20 && q.FailureRate >= 0.4)
		ranked = append(ranked, groupRoutingRank{c, q, score, degraded})
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		if ranked[i].degraded != ranked[j].degraded {
			return !ranked[i].degraded
		}
		if math.Abs(ranked[i].score-ranked[j].score) > 0.0001 {
			return ranked[i].score > ranked[j].score
		}
		return isOpenAIAccountCandidateBetter(ranked[i].candidate, ranked[j].candidate)
	})
	// Every 50th selection may lead with a non-degraded unknown candidate to
	// collect evidence. Never bypass hard gates, force a live request, or probe
	// a candidate known to have a recent failure streak.
	n := s.stats.routingQuality.selections.Add(1)
	if n%50 == 0 {
		for i := 1; i < len(ranked); i++ {
			if !ranked[i].degraded && ranked[i].quality.Samples < 5 {
				c := ranked[i]
				copy(ranked[1:i+1], ranked[:i])
				ranked[0] = c
				break
			}
		}
	}
	order := make([]openAIAccountCandidateScore, 0, len(ranked))
	for _, r := range ranked {
		c := r.candidate
		c.score = r.score
		order = append(order, c)
	}
	return order
}

func (s *defaultOpenAIAccountScheduler) applyGroupRoutingOrder(req OpenAIAccountScheduleRequest, plan *openAIAccountLoadPlan) {
	order := s.groupRoutingOrder(req, *plan)
	if len(order) == 0 {
		return
	}
	if req.routingObservation != nil {
		req.routingObservation.ProposedAccountID = order[0].account.ID
		if len(plan.selectionOrder) > 0 {
			req.routingObservation.OriginalAccountID = plan.selectionOrder[0].account.ID
		}
		for _,candidate := range order[:min(5,len(order))] {
			q:=s.stats.routingQuality.snapshot(candidate.account.ID,canonicalOpenAIAccountSchedulingModel(candidate.account,req.RequestedModel),time.Now())
			req.routingObservation.Ranks=append(req.routingObservation.Ranks,RoutingRankView{AccountID:candidate.account.ID,Score:candidate.score,Samples:q.Samples,FailureRate:q.FailureRate,Degraded:q.ConsecutiveFailures>=3||(q.Samples>=20&&q.FailureRate>=0.4)})
		}
	}
	if req.routingPolicy.Mode == "active" {
		plan.selectionOrder = order
		return
	}
	// Sampling prevents unbounded per-request persistent logs. No prompts,
	// credentials, email addresses or user identifiers enter this record.
	if s.stats.routingQuality.selections.Load()%100 == 0 && len(plan.selectionOrder) > 0 {
		slog.Info("group_routing_shadow", "group_id", req.routingPolicy.GroupID, "strategy", req.routingPolicy.Strategy, "original_account_id", plan.selectionOrder[0].account.ID, "proposed_account_id", order[0].account.ID)
	}
}
