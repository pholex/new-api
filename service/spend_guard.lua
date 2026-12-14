-- The receipt binds a request to its admission windows, even across midnight.
-- All amounts are integer micro-USD. Validate every limit before any charge.
local receipt = KEYS[1]
local op, uid, token, video = ARGV[1], ARGV[2], ARGV[3], ARGV[4]
local amount, unit, ttl = tonumber(ARGV[5]), tonumber(ARGV[6]), tonumber(ARGV[7])
local now = tonumber(redis.call('TIME')[1])
local hour, day = math.floor(now / 3600), math.floor((now + 32400) / 86400)
local prefix = 'new-api:{spend}:v1:'
if op == 'status' then
    local function used(scope, id, window)
        if id == '0' then return 0 end
        return tonumber(redis.call('HGET', prefix .. scope .. ':' .. id .. ':' .. window, 'total') or '0')
    end
    return {(hour + 1) * 3600, (day + 1) * 86400 - 32400,
        used('platform-hour', 'all', hour), used('platform-day', 'all', day),
        used('user-day', uid, day), used('key-hour', token, hour), used('key-day', token, day)}
end
local old = redis.call('HMGET', receipt, 'state', 'amount', 'hour', 'day', 'user', 'token', 'video')
if old[1] then
    if old[1] == 'done' then
        if op == 'finish' or op == 'pending' then return 'ok' end
        return 'closed'
    end
    hour, day, uid, token, video = old[3], old[4], old[5], old[6], old[7]
elseif op ~= 'open' then
    if op == 'finish' then return 'missing' end
    return 'closed'
end
local held = tonumber(old[2]) or 0
local admission = op == 'open' or op == 'raise'
if admission then amount = math.max(held, amount) end
if op == 'stream' then amount = math.max(held, amount) end
local delta = amount - held
local slots = prefix .. 'video:' .. uid
if video == '1' and not old[1] then
    redis.call('ZREMRANGEBYSCORE', slots, '-inf', now)
    if redis.call('ZCARD', slots) >= tonumber(ARGV[13]) then return 'video' end
end
local scopes = {
    {'platform-hour', 'all:' .. hour, tonumber(ARGV[8])},
    {'platform-day', 'all:' .. day, tonumber(ARGV[9])},
    {'user-day', uid .. ':' .. day, tonumber(ARGV[10])}
}
if token ~= '0' then
    table.insert(scopes, {'key-hour', token .. ':' .. hour, tonumber(ARGV[11])})
    table.insert(scopes, {'key-day', token .. ':' .. day, tonumber(ARGV[12])})
end
local stop = false
for _,scope in ipairs(scopes) do
    local k = prefix .. scope[1] .. ':' .. scope[2]
    local total = tonumber(redis.call('HGET', k, 'total') or '0')
    local limit = unit * scope[3]
    if admission and delta > 0 and (total >= limit or total + delta > limit) then return 'limit' end
    scope[4], scope[5] = k, total + delta
    if scope[5] < 0 then return 'closed' end
    if scope[5] >= limit then stop = true end
end
local alerts = {}
for _,scope in ipairs(scopes) do
    local k, total = scope[4], scope[5]
    redis.call('HINCRBY', k, 'total', delta)
    for _,pct in ipairs({tonumber(ARGV[14]), tonumber(ARGV[15])}) do
        if total * 100 >= unit * scope[3] * pct and redis.call('HSETNX', k, 'alert' .. pct, 1) == 1 then
            table.insert(alerts, scope[1] .. '=' .. pct .. '%')
        end
    end
    redis.call('EXPIRE', k, ttl + 86400)
end
if video == '1' then
    if op == 'finish' then
        redis.call('ZREM', slots, receipt)
    else
        redis.call('ZADD', slots, now + ttl, receipt)
        redis.call('EXPIRE', slots, ttl)
    end
end
if op == 'finish' then
    redis.call('HSET', receipt, 'state', 'done')
    redis.call('EXPIRE', receipt, 300)
else
    redis.call('HSET', receipt, 'state', op, 'amount', amount, 'hour', hour, 'day', day, 'user', uid, 'token', token, 'video', video)
    redis.call('EXPIRE', receipt, ttl)
end
return ((op == 'stream' and stop) and 'limit' or 'ok') .. ':' .. table.concat(alerts, ', ')
