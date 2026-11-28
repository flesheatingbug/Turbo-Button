#!/usr/bin/env bash
# Build a bootable "Turbo Button Rescue" USB that boots STRAIGHT into Turbo Button (no installer,
# no desktop). Based on Arch's stock archiso 'releng' profile (correct boot setup for your archiso
# version), with Turbo Button + your relay settings baked in and auto-started at boot. Run on an
# Arch/CachyOS box:
#     sudo ./build-rescue-iso.sh            # build + write to the detected USB
#     sudo ./build-rescue-iso.sh --iso-only # just build the .iso
set -euo pipefail
SELF="$(cd "$(dirname "$0")" && pwd)"
DEV=""; CONF="$SELF/turbobutton.conf"; ISO_ONLY=0
die(){ echo "Error: $*" >&2; exit 1; }
while [ $# -gt 0 ]; do case "$1" in
  -d) DEV="$2"; shift 2;; -c) CONF="$2"; shift 2;; --iso-only) ISO_ONLY=1; shift;;
  -h|--help) echo "Usage: sudo $0 [-d /dev/sdX] [-c turbobutton.conf] [--iso-only]"; exit 0;;
  *) die "unknown option $1";; esac; done
[ "$(id -u)" = 0 ] || exec sudo -- "$0" ${DEV:+-d "$DEV"} ${CONF:+-c "$CONF"} $([ "$ISO_ONLY" = 1 ] && echo --iso-only)
command -v mkarchiso >/dev/null || { echo "==> Installing archiso"; pacman -S --needed --noconfirm archiso || die "couldn't install archiso"; }
RELENG=/usr/share/archiso/configs/releng
[ -d "$RELENG" ] || die "archiso 'releng' profile not found at $RELENG"

# Agent (download if not already next to the script)
AGENT="$SELF/turbobutton"
if [ ! -f "$AGENT" ]; then
  echo "==> Downloading the Turbo Button agent"
  URL="https://github.com/flesheatingbug/Turbo-Button/releases/download/latest/TurboButton-linux-x86_64"
  if command -v curl >/dev/null; then curl -fL "$URL" -o "$AGENT"; else wget -O "$AGENT" "$URL"; fi || die "couldn't download the agent; put 'turbobutton' next to this script"
fi

PROFILE="$SELF/turbo-iso-build"
rm -rf "$PROFILE"; cp -a --no-preserve=ownership "$RELENG" "$PROFILE"

echo "==> Customising the archiso profile"
sed -i 's/^iso_name=.*/iso_name="turbobutton-rescue"/; s/^iso_label=.*/iso_label="TBRESCUE"/; s/^iso_application=.*/iso_application="Turbo Button Rescue"/; s/^iso_publisher=.*/iso_publisher="Turbo Button"/' "$PROFILE/profiledef.sh"
# archiso only forces permissions for files listed here — make our launcher/agent executable.
sed -i '/^file_permissions=(/a\  ["/usr/local/bin/turbo-start"]="0:0:755"\n  ["/root/turbobutton"]="0:0:755"\n  ["/root/turbobutton.conf"]="0:0:600"' "$PROFILE/profiledef.sh"

# Branding: Turbo Button instead of Arch at the console.
echo 'turbobutton' > "$PROFILE/airootfs/etc/hostname"
printf 'Turbo Button Rescue (\\l)\n\n' > "$PROFILE/airootfs/etc/issue"
rm -f "$PROFILE/airootfs/etc/os-release"
cat > "$PROFILE/airootfs/etc/os-release" <<'OSR'
NAME="Turbo Button Rescue"
PRETTY_NAME="Turbo Button Rescue"
ID=turbobutton
ID_LIKE=arch
ANSI_COLOR="1;32"
OSR

# Extra packages for offline-Windows work + friendly Wi-Fi
printf '%s\n' ntfs-3g chntpw smartmontools networkmanager exfatprogs dialog >> "$PROFILE/packages.x86_64"
sort -u "$PROFILE/packages.x86_64" -o "$PROFILE/packages.x86_64"

# Use NetworkManager (nmtui is a friendly Wi-Fi chooser); drop releng's networkd/iwd autostart to avoid clashes
WANTS="$PROFILE/airootfs/etc/systemd/system/multi-user.target.wants"
mkdir -p "$WANTS"
ln -sf /usr/lib/systemd/system/NetworkManager.service "$WANTS/NetworkManager.service"
rm -f "$WANTS/systemd-networkd.service" "$WANTS/iwd.service" \
      "$PROFILE/airootfs/etc/systemd/system/sockets.target.wants/systemd-networkd.socket" \
      "$PROFILE/airootfs/etc/systemd/system/network-online.target.wants/systemd-networkd-wait-online.service" 2>/dev/null || true

# Boot straight into Turbo Button instead of the Arch install prompt (releng autologins root on tty1
# and runs ~/.automated_script.sh via ~/.zlogin — we replace that script).
cat > "$PROFILE/airootfs/root/.automated_script.sh" <<'AUTO'
#!/usr/bin/env bash
if [[ "$(tty)" == "/dev/tty1" ]]; then exec /usr/local/bin/turbo-start; fi
AUTO

install -d "$PROFILE/airootfs/usr/local/bin"
cat > "$PROFILE/airootfs/usr/local/bin/turbo-start" <<'START'
#!/usr/bin/env bash
setfont ter-118b 2>/dev/null || true
clear
cat <<'BANNER'

   ████████╗██╗   ██╗██████╗ ██████╗  ██████╗
      ██║   ██║   ██║██████╔╝██████╔╝██║   ██║
      ██║   ╚██████╔╝██║  ██║██████╔╝╚██████╔╝
      ╚═╝    ╚═════╝ ╚═╝  ╚═╝╚═════╝  ╚═════╝
            B U T T O N  ·  R E S C U E

BANNER
echo "  Starting network..."
systemctl start NetworkManager 2>/dev/null
ok=0; for i in $(seq 1 12); do nm-online -q -t 2 && { ok=1; break; }; sleep 1; done
if [[ $ok -ne 1 ]]; then
  echo; echo "  No network yet — opening the Wi-Fi chooser (wired connects on its own)."; sleep 2
  nmtui connect || nmtui || true
fi
echo; echo "  Launching Turbo Button..."; echo
cd /root 2>/dev/null || cd /
chmod +x ./turbobutton 2>/dev/null || true
if [[ -x ./turbobutton ]]; then
  while true; do
    ./turbobutton --rescue || true
    echo; echo "  Turbo Button stopped.  [r] restart   [w] Wi-Fi   [s] shell   [p] power off"
    read -rn1 -p "  > " k; echo
    case "$k" in w|W) nmtui || true;; s|S) bash || true;; p|P) poweroff;; *) :;; esac
  done
else echo "  turbobutton binary missing."; exec bash; fi
START
chmod +x "$PROFILE/airootfs/usr/local/bin/turbo-start" "$PROFILE/airootfs/root/.automated_script.sh"

printf '\nTurbo Button Rescue — "turbo-start" relaunches, "nmtui" for Wi-Fi, "poweroff" to shut down.\n\n' > "$PROFILE/airootfs/etc/motd"

# Bake in the agent and relay settings
install -Dm755 "$AGENT" "$PROFILE/airootfs/root/turbobutton"
if [ -f "$CONF" ]; then install -Dm600 "$CONF" "$PROFILE/airootfs/root/turbobutton.conf"; echo "==> Baking in relay settings from $CONF";
else echo "!! No turbobutton.conf — the stick works on the same Wi-Fi but won't auto-connect to your relay."; fi

cleanup(){ rm -rf "$PROFILE"; }
trap cleanup EXIT
OUT="$SELF/out"; WORK="$(mktemp -d)"; mkdir -p "$OUT"
echo "==> Building the ISO (first run downloads packages; takes several minutes)"
mkarchiso -v -w "$WORK" -o "$OUT" "$PROFILE"
rm -rf "$WORK"
ISO="$(ls -t "$OUT"/*.iso 2>/dev/null | head -1)"
[ -f "$ISO" ] || die "build finished but no ISO was produced (see the log above)"
echo "==> Built: $ISO  ($(du -h "$ISO" | cut -f1))"

[ "$ISO_ONLY" = 1 ] && { echo "Write it with: sudo dd if=$ISO of=/dev/sdX bs=4M status=progress conv=fsync"; exit 0; }

# ---- write to USB (archiso ISO is isohybrid: plain dd boots BIOS + UEFI) ----
if [ -z "$DEV" ]; then
  CANDS=$(lsblk -dpno NAME,RM,TRAN 2>/dev/null | awk '($2==1)||($3=="usb"){print $1}')
  N=$(printf '%s\n' "$CANDS" | grep -c . || true)
  [ "${N:-0}" -eq 0 ] && { echo "No USB detected. Write it with: sudo dd if=$ISO of=/dev/sdX bs=4M status=progress conv=fsync"; exit 0; }
  if [ "$N" -eq 1 ]; then DEV="$CANDS"; echo "Found USB: $DEV ($(lsblk -dno SIZE,MODEL "$DEV" | tr -s ' '))";
  else echo "Removable disks:"; printf '%s\n' "$CANDS" | while read -r d; do echo "  $d  $(lsblk -dno SIZE,MODEL "$d" | tr -s ' ')"; done; read -rp "Which one? " DEV; fi
fi
[ -b "$DEV" ] || die "$DEV is not a block device"
[ "$(lsblk -dno TYPE "$DEV" 2>/dev/null)" = disk ] || die "$DEV must be the whole disk (e.g. /dev/sdc), not a partition"
echo "About to ERASE $DEV ($(lsblk -dno SIZE,MODEL "$DEV" | tr -s ' '))."
read -rp "Type ERASE to write the rescue stick: " okk; [ "$okk" = ERASE ] || die "cancelled"
for p in $(lsblk -nro NAME "$DEV" | tail -n +2); do umount "/dev/$p" 2>/dev/null || true; done
echo "==> Writing $ISO to $DEV"
dd if="$ISO" of="$DEV" bs=4M status=progress conv=fsync
sync
echo; echo "Done. Boot the dead PC from $DEV (BIOS or UEFI) — it comes straight up in Turbo Button."
