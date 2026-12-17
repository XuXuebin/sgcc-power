#!/bin/sh
# sgcc-power 启动脚本
# fnOS 的文件服务不保留可执行位，因此把二进制复制到容器可写层后执行。
set -e
if [ -f /data/.env ]; then
  set -a
  . /data/.env
  set +a
fi
cp /app/sgcc-power /tmp/sgcc-power
chmod +x /tmp/sgcc-power
exec /tmp/sgcc-power >> /data/app.log 2>&1
