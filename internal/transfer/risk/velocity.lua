local t = redis.call("TIME")
local now = tonumber(t[1] * 1000 + math.floor(tonumber(t[2]) / 1000))
local count_window = tonumber(ARGV[2])
local amount_window = tonumber(ARGV[3])

redis.call("ZREMRANGEBYSCORE", KEYS[1], "-inf", now - amount_window)
redis.call("ZADD", KEYS[1], "NX", now, ARGV[1])
redis.call("PEXPIRE", KEYS[1], amount_window)

local count = redis.call("ZCOUNT", KEYS[1], now - count_window, "+inf")
local amount = 0
for _, member in ipairs(redis.call("ZRANGE", KEYS[1], 0, -1)) do
	amount = amount + tonumber(string.match(member, ":(%d+)$"))
end

return {count, amount}
