#!/usr/bin/env bash
# EXPERIMENTAL AND UNTESTED ON HARDWARE. The supported way is Raspberry Pi's own rpi-usb-gadget (docs/setup-pi.md).
#
# Why this exists: rpi-usb-gadget shows up as RNDIS on Windows, which needs a driver installed by an admin.
# Windows 11 ships its own driver for USB NCM devices, so a gadget that says it is NCM should need nothing.
# This script builds that gadget. Don't run it while rpi-usb-gadget is on.
#   sudo ./usb-ncm-experimental.sh up | down
set -euo pipefail
G=/sys/kernel/config/usb_gadget/capri
IP=10.55.0.1/28
down() {
  [ -d $G ] || return 0
  echo "" > $G/UDC || true
  rm -f $G/os_desc/c.1 $G/configs/c.1/ncm.usb0
  rmdir $G/configs/c.1/strings/0x409 $G/configs/c.1 $G/functions/ncm.usb0 $G/strings/0x409 $G
  nmcli con delete capri-usb 2>/dev/null || true
}
up() {
  modprobe libcomposite
  mountpoint -q /sys/kernel/config || mount -t configfs none /sys/kernel/config
  udc=$(ls /sys/class/udc | head -1)
  [ -n "$udc" ] || { echo "No USB device controller. Add 'dtoverlay=dwc2,dr_mode=peripheral' under [all] in /boot/firmware/config.txt and reboot."; exit 1; }
  serial=$(tr -d '\0' < /sys/firmware/devicetree/base/serial-number)
  h=$(printf %s "$serial" | sha256sum)
  mkdir -p $G && cd $G
  echo 0x1d6b > idVendor; echo 0x0104 > idProduct; echo 0x0100 > bcdDevice; echo 0x0200 > bcdUSB
  echo 0xEF > bDeviceClass; echo 0x02 > bDeviceSubClass; echo 0x01 > bDeviceProtocol
  mkdir -p strings/0x409 configs/c.1/strings/0x409 functions/ncm.usb0/os_desc/interface.ncm
  echo "$serial" > strings/0x409/serialnumber; echo Capri > strings/0x409/manufacturer; echo "Capri link" > strings/0x409/product
  echo NCM > configs/c.1/strings/0x409/configuration; echo 250 > configs/c.1/MaxPower
  echo "02:${h:0:2}:${h:2:2}:${h:4:2}:${h:6:2}:01" > functions/ncm.usb0/dev_addr
  echo "02:${h:0:2}:${h:2:2}:${h:4:2}:${h:6:2}:02" > functions/ncm.usb0/host_addr
  echo WINNCM > functions/ncm.usb0/os_desc/interface.ncm/compatible_id   # tells Windows to load its own NCM driver
  echo 1 > os_desc/use; echo 0xcd > os_desc/b_vendor_code; echo MSFT100 > os_desc/qw_sign
  ln -s functions/ncm.usb0 configs/c.1/; ln -s configs/c.1 os_desc/
  echo "$udc" > UDC
  # Give the host an address, but no gateway or DNS, so its normal internet is left alone.
  mkdir -p /etc/NetworkManager/dnsmasq-shared.d
  printf 'dhcp-option=3\ndhcp-option=6\n' > /etc/NetworkManager/dnsmasq-shared.d/capri.conf
  nmcli con add type ethernet ifname "$(cat functions/ncm.usb0/ifname)" con-name capri-usb ipv4.method shared ipv4.addresses $IP ipv6.method disabled
  nmcli con up capri-usb
}
[ "$(id -u)" = 0 ] || { echo "Run this with sudo."; exit 1; }
case "${1:-}" in up) down; up;; down) down;; *) echo "usage: $0 up|down"; exit 2;; esac
