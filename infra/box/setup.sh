#!/bin/sh
# Runs once, as root, when the box is made (main.tf's user_data). Changing it
# makes a new box: nothing on one is worth keeping.
set -eu

# The box has little memory (main.tf), and a deploy needs more while it unpacks images.
fallocate -l 1G /swapfile
chmod 600 /swapfile
mkswap /swapfile
swapon /swapfile
echo '/swapfile none swap sw 0 0' >> /etc/fstab

# Security updates install themselves (Ubuntu's default). Those that need a
# restart get one at 20:00 UTC, 3 in the morning in Vietnam: a minute offline.
cat > /etc/apt/apt.conf.d/60katana <<'CONF'
Unattended-Upgrade::Automatic-Reboot "true";
Unattended-Upgrade::Automatic-Reboot-Time "20:00";
CONF

# live-restore: updating Docker leaves the containers running.
mkdir -p /etc/docker
cat > /etc/docker/daemon.json <<'CONF'
{ "live-restore": true, "log-driver": "local", "log-opts": { "max-size": "20m", "max-file": "5" } }
CONF
export DEBIAN_FRONTEND=noninteractive
apt-get update
apt-get install -y docker.io docker-compose-v2

# Two secrets are made here and never leave. A new box makes new ones, which
# ends live tokens: they last five minutes at most.
umask 077
mkdir -p /etc/katana /opt/katana
echo "REDIS_PASSWORD=$(openssl rand -hex 32)" > /etc/katana/redis.env
{ cat /etc/katana/redis.env; echo "SIGNING_SECRET=$(openssl rand -hex 32)"; } > /etc/katana/signing.env
touch /etc/katana/ready
