#!/bin/sh
export PATH=/run/current-system/sw/bin
ln --symbolic --force --no-dereference "${0%/bin/*}" /run/current-system
systemctl restart ranka.service
sleep 1
touch /switched
