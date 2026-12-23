#!/bin/sh
export PATH=/run/current-system/sw/bin
systemctl restart ranka.service
sleep 1
touch /switched
