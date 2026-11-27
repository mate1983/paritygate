#!/bin/sh
# Stand-in for the port. Same observable behavior, different code.
msg="hello $1"
printf '%s\n' "$msg"