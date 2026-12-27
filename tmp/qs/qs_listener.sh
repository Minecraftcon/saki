#!/bin/bash
LOG=/data/data/com.termux/files/home/saki/tmp/qs/qs_listener.log
: > "$LOG"
echo "listener started $(date +%H:%M:%S.%N | cut -c1-12)" >> "$LOG"
for i in $(seq 1 90); do
  ts=$(date +%H:%M:%S.%N | cut -c1-12)
  {
    echo "=== $ts ==="
    su -c 'dumpsys gfxinfo com.android.systemui' 2>/dev/null | grep -E 'Total frames rendered|Janky frames|Missed Vsync|Slow UI thread|Frame deadline missed'
    echo "-- SF --"
    su -c 'dumpsys SurfaceFlinger' 2>/dev/null | grep -E 'Total missed frame count|HWC missed|GPU missed'
  } >> "$LOG"
  sleep 0.5
done
echo "listener done $(date +%H:%M:%S)" >> "$LOG"
