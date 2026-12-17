-- name: ConsumeAuthRateLimit :one
INSERT INTO auth_rate_limits (scope, subject_key, used, expires_at)
VALUES ($1, $2, 1, statement_timestamp() + make_interval(secs => sqlc.arg(window_seconds)::integer))
ON CONFLICT (scope, subject_key) DO UPDATE
SET used = CASE WHEN auth_rate_limits.expires_at <= statement_timestamp() THEN 1 ELSE auth_rate_limits.used + 1 END,
    expires_at = CASE WHEN auth_rate_limits.expires_at <= statement_timestamp()
        THEN EXCLUDED.expires_at ELSE auth_rate_limits.expires_at END
WHERE auth_rate_limits.expires_at <= statement_timestamp() OR auth_rate_limits.used < sqlc.arg(max_requests)::integer
RETURNING expires_at;

-- name: GetAuthRateLimitRetryAfter :one
SELECT greatest(1, ceil(extract(epoch FROM expires_at - statement_timestamp())))::integer AS retry_after
FROM auth_rate_limits WHERE scope = $1 AND subject_key = $2;

-- name: ClearAuthRateLimitWindow :exec
DELETE FROM auth_rate_limits WHERE scope = $1 AND subject_key = $2 AND expires_at = $3;

-- name: ClearAuthRateLimit :exec
DELETE FROM auth_rate_limits WHERE scope = $1 AND subject_key = $2;

-- name: PruneExpiredAuthRateLimits :exec
DELETE FROM auth_rate_limits
WHERE (scope, subject_key) IN (
    SELECT scope, subject_key FROM auth_rate_limits WHERE expires_at <= statement_timestamp()
    ORDER BY expires_at LIMIT 1000 FOR UPDATE SKIP LOCKED
);
