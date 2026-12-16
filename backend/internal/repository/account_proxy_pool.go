package repository

import (
	"context"
	"errors"
	"fmt"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/redis/go-redis/v9"
	"strconv"
	"time"
)

// 独立于账号总并发。游标、出口槽和当日请求数由同一 Redis 脚本更新。
var reserveProxySlot = redis.NewScript(`
local now=tonumber(redis.call('TIME')[1])
local last=redis.call('GET',KEYS[1])
local n=#KEYS-2
local start=1
for i=1,n do
    if last==ARGV[i+3] then start=i%n+1 end
end
for offset=0,n-1 do
    local i=(start+offset-1)%n+1
    local key=KEYS[i+2]
    redis.call('ZREMRANGEBYSCORE',key,'-inf',now-tonumber(ARGV[2]))
    if redis.call('ZCARD',key)<tonumber(ARGV[1]) then
        redis.call('ZADD',key,now,ARGV[3])
        redis.call('EXPIRE',key,ARGV[2])
        redis.call('SET',KEYS[1],ARGV[i+3],'EX',ARGV[2])
        redis.call('HINCRBY',KEYS[2],ARGV[i+3],1)
        redis.call('EXPIRE',KEYS[2],172800)
        return i
    end
end
return 0`)

func accountPoolPrefix(id int64) string { return fmt.Sprintf("concurrency:proxy_pool:{%d}:", id) }
func poolCounter(id int64) string {
	return accountPoolPrefix(id) + time.Now().UTC().Add(8*time.Hour).Format("20060102")
}
func (r *accountRepository) ReserveProxy(ctx context.Context, id int64, cfg service.AccountProxyPool, request string) (*service.Proxy, error) {
	cache, ok := r.pool.(*concurrencyCache)
	if !ok {
		return nil, errors.New("proxy concurrency cache unavailable")
	}
	proxies, err := r.loadProxies(ctx, cfg.IDs)
	if err != nil {
		return nil, err
	}
	keys := []string{accountPoolPrefix(id) + "cursor", poolCounter(id)}
	args := []interface{}{cfg.Limit, cache.slotTTLSeconds, request}
	available := make([]*service.Proxy, 0, len(cfg.IDs))
	for _, pid := range cfg.IDs {
		p := proxies[pid]
		if p == nil || !p.IsActive() || p.IsExpired(time.Now()) {
			continue
		}
		keys = append(keys, accountPoolPrefix(id)+"proxy:"+strconv.FormatInt(pid, 10))
		args = append(args, pid)
		available = append(available, p)
	}
	if len(available) == 0 {
		return nil, errors.New("no active proxy")
	}
	index, err := reserveProxySlot.Run(ctx, cache.rdb, keys, args...).Int()
	if err != nil {
		return nil, err
	}
	if index == 0 {
		return nil, errors.New("all proxy slots are occupied")
	}
	return available[index-1], nil
}
func (r *accountRepository) ReleaseProxy(ctx context.Context, id, pid int64, request string) error {
	return r.pool.(*concurrencyCache).rdb.ZRem(ctx, accountPoolPrefix(id)+"proxy:"+strconv.FormatInt(pid, 10), request).Err()
}
func (c *concurrencyCache) ProxyPoolUsage(ctx context.Context, id int64, ids []int64) ([]service.ProxyPoolUsage, error) {
	now, err := c.rdb.Time(ctx).Result()
	if err != nil {
		return nil, err
	}
	counts, err := c.rdb.HGetAll(ctx, poolCounter(id)).Result()
	if err != nil {
		return nil, err
	}
	pipe := c.rdb.Pipeline()
	commands := make([]*redis.IntCmd, 0, len(ids))
	for _, pid := range ids {
		commands = append(commands, pipe.ZCount(ctx, accountPoolPrefix(id)+"proxy:"+strconv.FormatInt(pid, 10), fmt.Sprintf("(%d", now.Unix()-int64(c.slotTTLSeconds)), "+inf"))
	}
	if _, err = pipe.Exec(ctx); err != nil {
		return nil, err
	}
	out := make([]service.ProxyPoolUsage, 0, len(ids))
	for i, pid := range ids {
		var count int64
		if value, found := counts[strconv.FormatInt(pid, 10)]; found {
			count, err = strconv.ParseInt(value, 10, 64)
			if err != nil {
				return nil, err
			}
		}
		out = append(out, service.ProxyPoolUsage{ProxyID: pid, Active: commands[i].Val(), Requests: count})
	}
	return out, nil
}
