#!/bin/sh
# Stand-in for the legacy decoder: frame bytes on stdin, JSON projection on
# stdout.
hex=$(od -An -v -tx1 | tr -d ' \n')
len=$(( ${#hex} / 2 ))
printf '{"type":"device_report","len":%d,"hex":"%s"}\n' "$len" "$hex"