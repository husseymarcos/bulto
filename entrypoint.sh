#!/bin/sh
set -eu

# The deploy volume may start empty: make sure the writable dirs exist.
mkdir -p storage/app/private storage/app/public storage/framework/sessions storage/logs

# Only the web process (the binary with no arguments) migrates, before it
# starts serving. Workers and the scheduler run subcommands and skip this,
# so migrations never race across roles. If migrating fails, the container
# exits and Kamal keeps serving the previous version.
if [ "$#" -eq 1 ] && [ "$1" = "./app" ]; then
    ./app migrate --force
fi

exec "$@"
