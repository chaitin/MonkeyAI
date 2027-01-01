#!/bin/sh
set -eu

case " $(cat /proc/cmdline) " in
  *" monkeyai.guest=1 "*) ;;
  *) echo '缺少平台虚拟机启动标识' >&2; exit 1 ;;
esac

set -- /workspace /root /var/lib/monkeyai /var/lib/monkeyai/state
case " $(cat /proc/cmdline) " in
  *" monkeyai.schema_version=2 "*) set -- "$@" /home ;;
  *" monkeyai.schema_version=1 "*) ;;
  *" monkeyai.schema_version="*) echo '虚拟机不支持该环境规格版本' >&2; exit 1 ;;
esac
for path in "$@"; do
  test ! -L "$path"
  if test -e /var/lib/monkeyai/.initialized; then
    test -d "$path"
  else
    mkdir -p "$path"
  fi
done
if test ! -e /var/lib/monkeyai/.initialized; then
  chown 0:0 /workspace /root /var/lib/monkeyai /var/lib/monkeyai/state
  chmod 755 /var/lib/monkeyai
  chmod 700 /root /var/lib/monkeyai/state
  touch /var/lib/monkeyai/.initialized
  sync
fi

test -d /var/lib/monkeyai/state
exec /opt/monkeyai/monkeyai-guest
