#!/bin/sh
# Host keys are generated per container, so this target never shares a key with the others.
set -eu
ssh-keygen -A
install -d -m 0700 -o dev -g dev /home/dev/.ssh
install -m 0600 -o dev -g dev /seed-keys/id_ed25519.pub /home/dev/.ssh/authorized_keys
for project in javaapp pyapp rustapp nodeapp; do
  if [ ! -d "/home/dev/$project" ]; then
    cp -r "/seed-langs/$project" "/home/dev/$project"
    chown -R dev:dev "/home/dev/$project"
    su dev -c "cd /home/dev/$project && git init -q -b main \
      && git -c user.name=fixture -c user.email=fixture@localhost add -A \
      && git -c user.name=fixture -c user.email=fixture@localhost commit -qm 'fixture seed'"
  fi
done
# The npm packages were installed at build time in a throwaway copy; move them next to the project once.
if [ -d /tmp/warm-node/node_modules ] && [ ! -d /home/dev/nodeapp/node_modules ]; then
  mv /tmp/warm-node/node_modules /home/dev/nodeapp/node_modules
  chown -R dev:dev /home/dev/nodeapp/node_modules
fi
exec /usr/sbin/sshd -D -e
