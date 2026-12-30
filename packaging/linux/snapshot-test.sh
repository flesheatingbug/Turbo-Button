#!/bin/bash
# Real Snapper on a real Btrfs disk image: a swap file on the system's subvolume must be reported as
# the reason, and snapshots must work once it has a subvolume of its own. Run as root with a test
# binary (go test -c). Leaves a Snapper "root" config behind, so use a throwaway machine.
set -e
BIN=$(realpath "$1")
W=$(mktemp -d); mkdir "$W/m"
cleanup() { swapoff "$W/m/swap/swapfile" 2>/dev/null || true; umount "$W/m" 2>/dev/null || true; }
trap cleanup EXIT
truncate -s 2G "$W/img"; mkfs.btrfs -q "$W/img"; mount -o loop "$W/img" "$W/m"
snapper -c root create-config "$W/m"
export TURBO_SNAPPER_DIR=$W/m
check() { echo "== $1"; TURBO_SNAPPER_WANT=$2 "$BIN" -test.v -test.run SnapperReal; }

check "no swap file" ""
mkdir "$W/m/swap"; btrfs filesystem mkswapfile --size 64m "$W/m/swap/swapfile"; swapon "$W/m/swap/swapfile"
check "swap file on the same subvolume" "the swap file $W/m/swap/swapfile is in use"
swapoff "$W/m/swap/swapfile"; rm -r "$W/m/swap"
btrfs subvolume create "$W/m/swap"; btrfs filesystem mkswapfile --size 64m "$W/m/swap/swapfile"; swapon "$W/m/swap/swapfile"
check "swap file on its own subvolume" ""
[ "$(snapper --no-headers -c root list | grep -c 'Turbo Button')" = 2 ]
echo "All snapshot checks passed."
