#!/bin/sh
# A regression: the port adds punctuation the original does not emit.
printf 'hello %s!\n' "$1"