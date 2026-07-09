#!/bin/sh
if [ $# -eq 0 ]; then
    exec crond -f -l 2
else
    exec /app/presensi "$@"
fi
