#!/bin/sh
set -eu
if [ ! -d /fixtures/repository.git ]; then
  git init --bare /fixtures/repository.git
  git clone /fixtures/repository.git /tmp/seed
  cp -R /opt/factory/fixtures/slug-project/. /tmp/seed/
  mkdir -p /tmp/seed/.midnight/workflows
  cp /opt/factory/config/workflows/*.yaml /tmp/seed/.midnight/workflows/
  git -C /tmp/seed add .
  git -C /tmp/seed -c user.name=Fixture -c user.email=fixture@example.invalid -c commit.gpgsign=false commit -m 'Initial fixture'
  git -C /tmp/seed branch -M main
  git -C /tmp/seed push origin main
  git --git-dir=/fixtures/repository.git symbolic-ref HEAD refs/heads/main
fi
script_dir="$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"
cp "$script_dir/reject-once.sh" /fixtures/repository.git/hooks/pre-receive
chmod +x /fixtures/repository.git/hooks/pre-receive
