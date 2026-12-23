#!/bin/sh
# Host keys are generated per container, so the two targets never share a key.
set -eu
ssh-keygen -A
install -d -m 0700 -o dev -g dev /home/dev/.ssh
install -m 0600 -o dev -g dev /seed-keys/id_ed25519.pub /home/dev/.ssh/authorized_keys
if [ ! -d /home/dev/project ]; then
  cp -r /seed/common /home/dev/project
  printf 'package greet\n\n// Target identifies which fixture server this project lives on.\nconst Target = "%s"\n' "$TARGET" > /home/dev/project/internal/greet/target.go
  chown -R dev:dev /home/dev/project
  su dev -c 'cd /home/dev/project && git init -q -b main && git -c user.name=fixture -c user.email=fixture@localhost add -A && git -c user.name=fixture -c user.email=fixture@localhost commit -qm "fixture seed"'
fi
exec /usr/sbin/sshd -D -e
