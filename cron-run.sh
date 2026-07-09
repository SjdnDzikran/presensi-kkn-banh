#!/bin/sh
sleep $(awk 'BEGIN{srand(); print int(rand()*7200)}')
exec /app/presensi kkn >> /app/logs/presensi.log 2>&1
