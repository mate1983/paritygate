#!/bin/sh
# Same projection, different key order. The json comparator does not care.
data=$(od -An -v -tx1 | tr -d ' \n')
count=$(( ${#data} / 2 ))
echo "{\"hex\":\"$data\",\"type\":\"device_report\",\"len\":$count}"