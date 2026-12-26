#!/bin/sh
# Host keys are generated per container, so this target never shares a key with the others.
set -eu
ssh-keygen -A
install -d -m 0700 -o dev -g dev /home/dev/.ssh
install -m 0600 -o dev -g dev /seed-keys/id_ed25519.pub /home/dev/.ssh/authorized_keys
exec /usr/sbin/sshd -D -e
