#!/bin/sh
# Local/Compose key generation only; never contacts Kubernetes or a secret store.
set -eu
if [ "$#" -lt 3 ]; then
  echo 'usage: bootstrap.sh CLIENT_DIRECTORY HOST_DIRECTORY HOST [HOST ...]' >&2
  exit 1
fi
client=$1
host=$2
shift 2
umask 077
mkdir -p "$client" "$host"
if [ ! -f "$client/id_ed25519" ]; then
  ssh-keygen -q -t ed25519 -N '' -f "$client/id_ed25519"
fi
if [ ! -f "$host/ssh_host_ed25519_key" ]; then
  ssh-keygen -q -t ed25519 -N '' -f "$host/ssh_host_ed25519_key"
fi
printf 'restrict ' > "$host/authorized_keys"
cat "$client/id_ed25519.pub" >> "$host/authorized_keys"
: > "$client/known_hosts"
for endpoint in "$@"; do
  case "$endpoint" in ''|*[!a-zA-Z0-9.-]*) echo 'invalid SSH host name' >&2; exit 1 ;; esac
  printf '[%s]:2222 ' "$endpoint" >> "$client/known_hosts"
  cat "$host/ssh_host_ed25519_key.pub" >> "$client/known_hosts"
done
