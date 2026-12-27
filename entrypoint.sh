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

# A new images worker gives photos from before there were several thumbnail
# sizes the ones they lack; with none left this queues nothing. It waits
# because during a deploy the previous worker still takes jobs, and would run
# them the old way. Only a worker serving the images queue does this, so the
# mail/imports worker does not queue a second copy of every photo job.
case "$*" in
    *queue:work*'--queue='*images*)
        (sleep 60 && ./app photos:resize) &
        ;;
esac

exec "$@"
