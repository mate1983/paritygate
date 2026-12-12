#!/bin/sh
set -eu
value=$(cat)
printf '{"temperature":%s}\n' "$value"
