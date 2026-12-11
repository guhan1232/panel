#!/bin/sh
# 蜜罐日志 → 封禁名单 → nginx 重载（寒语馨面板反测绘规则，cron 每 10 分钟调用）
set -eu
LOG=/var/log/nginx/antimap-honeypot.log
MAP=/etc/nginx/conf.d/antimap-blacklisted.map

[ -s "$LOG" ] || exit 0

# 提取 IP，排除回环/内网，防误封本机
awk '{print $1}' "$LOG" \
  | grep -E '^[0-9a-fA-F:.]+$' \
  | grep -vE '^(127\.|10\.|192\.168\.|172\.(1[6-9]|2[0-9]|3[01])\.|::1|fe80)' \
  > /tmp/antimap-ban.$$ || true

n=0
# 防御：名单末尾必须以换行结尾，否则追加的条目会接在上一行注释后失效
if [ -n "$(tail -c 1 "$MAP")" ]; then echo >> "$MAP"; fi
while IFS= read -r ip; do
    [ -n "$ip" ] || continue
    grep -qF "\"$ip\" 1;" "$MAP" 2>/dev/null \
      || { echo "\"$ip\" 1;" >> "$MAP"; n=$((n+1)); }
done < /tmp/antimap-ban.$$
rm -f /tmp/antimap-ban.$$

[ "$n" -gt 0 ] || exit 0

# 配置校验通过才 reload，失败保留名单下次再试（绝不带病重载）
if ! nginx -t >/dev/null 2>&1; then
    echo "nginx -t failed, skip reload"
    exit 1
fi
systemctl reload nginx
: > "$LOG"
echo "$(date '+%F %T') antimap: banned $n new IP(s)"