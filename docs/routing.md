# Routing and local quota accounting

The engine never substitutes a different canonical checkpoint. It considers
only offerings supplied by discovery that pass all of these gates:

* exact canonical ID, enabled configured provider, configured API key (when required);
* verified-free tier, nonempty evidence, verification timestamp within the configured
  freshness limit, and no expired free-until date;
* positive support for requested capabilities, and a sufficient known context window
  when a context requirement is supplied;
* local group budget, health cooldown, and a single half-open recovery probe.

The server supplies the availability snapshot and requirements; the router
additionally rechecks immutable eligibility and quota/cooldown under a mutex
before each upstream attempt. A successful reservation must produce one attempt
record, even after cancellation. Retry/fallback control remains the server's
responsibility. In particular, it does not retry after response-stream commitment.

## Measured score

Lower is better. Stable ties use configured priority (lower is better), then
provider/model ID. Recent successful request durations have an exponentially
weighted moving average (EWMA, alpha 0.2) and nearest-rank p95. Observed latency
is `0.7 * EWMA + 0.3 * p95`, blended with a 1500 ms neutral prior until three
successful samples have been observed. Reliability uses a Beta(4,1) prior:
`(successes + 4) / (eligibleAttempts + 5)`; the reliability penalty is
`4000 ms * (1 - smoothedReliability)`. These two costs are summed. Request
errors and client cancellations are logged but do not penalize health/score.
429 responses do penalize upstream availability. The complete score components
are available via `Explain`. A bounded, sanitized explanation for request
logs is available via `SelectionReason` (call before reserving).

Every twentieth local reservation slot prefers an otherwise eligible candidate
with fewer than three recent eligible samples, if available. The next slot
returns to score order. No extra inference requests are launched for exploration,
and all normal gates remain in force. Under concurrency, the ranking snapshot
may be stale by the time the reservation succeeds; quotas and circuits are
still reserved atomically. The score uses whole-request latency (which can vary
with request/output length), not a claim that different prompts have comparable
latency. Individual model/provider comparisons should be interpreted accordingly.

## Health

Provider errors open the provider and endpoint circuits after three consecutive
failures. Open time begins at 30 seconds, with repeated failures doubling the
cooldown up to five minutes. A positive upstream Retry-After on a provider failure
(e.g. 503) opens its provider immediately and takes precedence over a shorter
normal circuit cooldown. A model-specific error opens only that offering for
five minutes; a key error opens its provider for ten minutes. A rate-limit
error cools down the entire configured quota group for the upstream Retry-After
value (or 60 seconds when none is reported).

Once cooldown expires, one reservation obtains a half-open probe lease; a
successful probe returns to normal. Failed, rejected or cancelled probe
attempts release their lease without pretending that the provider succeeded.
A time-limited lease prevents a crashed client from trapping the provider
forever. In-flight completions do not clear a still-active cooldown.

## Quotas and durability

A quota group is a group of authorized providers assumed to share the same
request budget. If no group is configured, a provider is its own group.
Group RPM/day limits use the minimum positive configured member limit, and
zero means no configured local limit. The minute budget is a rolling 60-second
window. Day limits use a UTC calendar day (conservative for historical clock
regression but not a claim about a provider's actual reset time). Every outbound
attempt reservation counts, regardless of the result; cancellation and errors
may already have consumed provider request quota. A provider with distinct
per-key, token, or billing limits requires an appropriate provider-specific
configuration or separate future adapter. This implementation cannot discover
or guarantee quota consumed outside this single router process.

Statistics are explicitly **local estimates** and not provider-reported
remaining quotas. Daily-limit predictions are linear projections from current
UTC-day request count; no value is emitted before five minutes, or if depletion
is not projected before UTC midnight. Retry-After acts on provider-reported
cooldown signals, not constructed quota numbers.

When DataDir is enabled, recent attempt history, circuits, and quota usage are
atomically written to `routing-state.json` (0600) with file and directory
synchronization. Outbound calls are allowed only after the reservation has
been persisted successfully. A failed write or corrupt read fails closed and
is exposed through stats; restore a trusted backup and restart if necessary.
Running multiple router instances against one DataDir is unsupported: the
in-process mutex does not provide distributed locking.

## Analytics

The recent statistics use the last 2 hours and at most 64 attempts per
offering, further bounded by global retention of 512 attempts. The history
is newest first; price-evidence/rejection diagnostic strings are removed
from request records. No prompt, response body or API key is retained by
the routing package. Provider/model aggregate statistics are calculated from
retained history. Old samples are excluded from scoring and percentile
analytics even if still present in the bounded audit history.

Latency p50/p95 are calculated only for successful requests with measured
duration. TTFB and actual TTFT are separate statistics and are absent when
unavailable. Tokens/second is emitted only when actual first-token timing and
provider-reported output-token counts are supplied, using output tokens divided
by elapsed generation time after TTFT. This is an observed effective generation
rate, not a standardized benchmark.
