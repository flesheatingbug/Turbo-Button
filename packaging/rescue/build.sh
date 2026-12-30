#!/bin/bash
# Builds the rescue ISO: a small Ubuntu that starts straight into `turbobutton rescue`.
# Usage, as root on Ubuntu 24.04 or newer: build.sh TURBOBUTTON-BINARY OUT.iso
# Needs: mmdebstrap xorriso squashfs-tools mtools dosfstools grub-common grub-pc-bin ubuntu-keyring
#
# Ubuntu because its shim, GRUB and kernel are signed, so Secure Boot can stay on, and because casper
# (its live-boot system) is what Ventoy is most used to starting.
set -euo pipefail
bin=$(realpath "$1") iso=$(realpath -m "$2")
work=$(mktemp -d)
trap 'rm -rf --one-file-system "$work"' EXIT
root=$work/root cd=$work/cd
mirror=${TURBO_MIRROR:-http://archive.ubuntu.com/ubuntu}

# The newest hardware kernel for this Ubuntu, without linux-firmware (500 MB, mostly Wi-Fi and graphics).
kernel='?exact-name(linux-image-generic-hwe-24.04)'
cat > "$work/sources.list" <<S
deb $mirror noble main universe
deb $mirror noble-updates main universe
deb $mirror noble-security main universe
S
mkdir -p "$work/apt/lists/partial" "$work/apt/cache/archives/partial" && touch "$work/apt/status"
aptopt=(-o Dir::Etc::sourcelist="$work/sources.list" -o Dir::Etc::sourceparts=- -o Dir::State="$work/apt" -o Dir::State::status="$work/apt/status"
  -o Dir::Cache="$work/apt/cache" -o APT::Architecture=amd64 -o APT::Architectures=amd64 -o APT::Sandbox::User=root
  -o Dir::Etc::trusted=/usr/share/keyrings/ubuntu-archive-keyring.gpg)
apt-get "${aptopt[@]}" update -q
image=$(apt-cache "${aptopt[@]}" depends "$kernel" | sed -n 's/.*Depends: \(linux-image-[0-9][^ ]*\)$/\1/p' | head -1)
[ -n "$image" ]
echo "Kernel: $image"

pkgs=(systemd-sysv udev dbus casper "$image" "linux-modules-${image#linux-image-}"
  ntfs-3g btrfs-progs xfsprogs exfatprogs dosfstools lvm2 cryptsetup-bin
  chntpw smartmontools nvme-cli gddrescue testdisk rsync efibootmgr pciutils usbutils
  systemd-resolved iproute2 iputils-ping curl ca-certificates procps less nano kbd console-setup zstd)
mmdebstrap --variant=minbase --include="$(IFS=,; echo "${pkgs[*]}")" \
  --dpkgopt='path-exclude=/usr/share/man/*' --dpkgopt='path-exclude=/usr/share/locale/*' \
  --dpkgopt='path-exclude=/usr/share/doc/*' --dpkgopt='path-include=/usr/share/doc/*/copyright' \
  noble "$root" "$work/sources.list"

install -m 755 "$bin" "$root/usr/local/bin/turbobutton"
cp -r "$(dirname "$0")/files/." "$root/"
chmod 755 "$root"/usr/local/bin/*
echo turbo-rescue > "$root/etc/hostname"
printf '127.0.0.1 localhost turbo-rescue\n' > "$root/etc/hosts"
rm -f "$root/etc/resolv.conf" && ln -s /run/systemd/resolve/stub-resolv.conf "$root/etc/resolv.conf"
# Of casper's desktop set-up steps, keep only what a system without users needs. This also drops
# 13swap, which would use the PC's own swap.
find "$root/usr/share/initramfs-tools/scripts/casper-bottom" -type f ! -name 05mountpoints ! -name 12fstab ! -name 18hostname \
  ! -name 25configure_init ! -name 25disable_cdrom.mount ! -name 43disable_updateinitramfs ! -name 99casperboot -delete
rm -f "$root"/etc/machine-id && touch "$root/etc/machine-id"
chroot "$root" systemctl enable turbo-rescue.service turbo-rescue-serial.service systemd-networkd systemd-resolved
chroot "$root" systemctl mask getty@tty1.service serial-getty@ttyS0.service casper-md5check.service systemd-networkd-wait-online.service \
  apt-daily.timer apt-daily-upgrade.timer e2scrub_all.timer fstrim.timer
chroot "$root" update-initramfs -u

mkdir -p "$cd"/{casper,boot/grub/i386-pc,EFI/boot,.disk}
cp -L "$root/boot/vmlinuz" "$cd/casper/vmlinuz"
cp -L "$root/boot/initrd.img" "$cd/casper/initrd"
rm -rf "$root"/boot/* "$root"/var/lib/apt/lists/* "$root"/var/cache/apt/*
mksquashfs "$root" "$cd/casper/filesystem.squashfs" -comp zstd -Xcompression-level 19 -noappend -quiet -no-progress
du -sx -B1 "$root" | cut -f1 > "$cd/casper/filesystem.size"
echo "Turbo Button Rescue" > "$cd/.disk/info"
cp "$(dirname "$0")/grub.cfg" "$cd/boot/grub/grub.cfg"

# Ubuntu's signed boot loaders and the memory test, from the same archive.
mkdir "$work/debs" && (cd "$work/debs" && apt-get "${aptopt[@]}" download shim-signed grub-efi-amd64-signed memtest86+)
for d in "$work"/debs/*.deb; do dpkg-deb -x "$d" "$work/x"; done
cp -L "$work/x/usr/lib/shim/shimx64.efi.signed.latest" "$cd/EFI/boot/bootx64.efi"
cp "$work/x/usr/lib/shim/mmx64.efi" "$cd/EFI/boot/mmx64.efi"
cp "$work/x/usr/lib/grub/x86_64-efi-signed/gcdx64.efi.signed" "$cd/EFI/boot/grubx64.efi"
cp "$work/x/boot/memtest86+x64.bin" "$work/x/boot/memtest86+x64.efi" "$cd/boot/"

# UEFI: the same files in a small FAT image. Old BIOS: GRUB for CDs and for sticks.
truncate -s 8M "$work/efi.img" && mkfs.vfat -n TURBOEFI "$work/efi.img" >/dev/null
mmd -i "$work/efi.img" ::/EFI ::/EFI/boot
mcopy -i "$work/efi.img" "$cd"/EFI/boot/*.efi ::/EFI/boot/
cp /usr/lib/grub/i386-pc/*.mod /usr/lib/grub/i386-pc/*.lst "$cd/boot/grub/i386-pc/"
grub-mkimage -O i386-pc-eltorito -p /boot/grub -o "$cd/boot/grub/i386-pc/eltorito.img" biosdisk iso9660 part_msdos part_gpt
(cd "$cd" && find . -type f ! -name md5sum.txt ! -name eltorito.img -print0 | sort -z | xargs -0 md5sum > md5sum.txt)

xorriso -as mkisofs -quiet -r -J -joliet-long -V TURBO_RESCUE -o "$iso" \
  --grub2-mbr /usr/lib/grub/i386-pc/boot_hybrid.img -partition_offset 16 --mbr-force-bootable \
  -append_partition 2 0xef "$work/efi.img" -appended_part_as_gpt \
  -c /boot.catalog -b /boot/grub/i386-pc/eltorito.img -no-emul-boot -boot-load-size 4 -boot-info-table --grub2-boot-info \
  -eltorito-alt-boot -e '--interval:appended_partition_2:::' -no-emul-boot "$cd"
ls -la "$iso"
