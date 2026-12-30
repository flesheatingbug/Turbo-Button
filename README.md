<div align="center">

# ▌TURBO BUTTON

**Press the button. Fix the PC.**

A portable repair agent for computer technicians. Run it on the customer's PC from a USB stick, scan the QR code with your phone, and work through the scan, the plan and the fixes with an AI (or without one). You approve every change, and it cleans up after itself when you're done.

[![Build](https://github.com/flesheatingbug/Turbo-Button/actions/workflows/build.yml/badge.svg)](https://github.com/flesheatingbug/Turbo-Button/actions/workflows/build.yml)
![Windows](https://img.shields.io/badge/Windows-10%20%2F%2011-33ff66?style=flat-square&labelColor=020b05)
![Linux](https://img.shields.io/badge/Linux-any%20distro-33ff66?style=flat-square&labelColor=020b05)
![Android](https://img.shields.io/badge/Android-8%2B-33ff66?style=flat-square&labelColor=020b05)
![No install](https://img.shields.io/badge/install-none-33ff66?style=flat-square&labelColor=020b05)

<img src="docs/media/hero.png" alt="The customer screen on the PC and the Turbo Button app on a phone, mid-repair" width="900">

### ⬇ Downloads

[**TurboButton.apk**](https://github.com/flesheatingbug/Turbo-Button/releases/download/latest/TurboButton.apk) (phone) ·
[**TurboButton.exe**](https://github.com/flesheatingbug/Turbo-Button/releases/download/latest/TurboButton.exe) (Windows) ·
[**TurboButton-x86_64.AppImage**](https://github.com/flesheatingbug/Turbo-Button/releases/download/latest/TurboButton-x86_64.AppImage) (Linux) ·
[**TurboButton-Rescue.iso**](https://github.com/flesheatingbug/Turbo-Button/releases/download/latest/TurboButton-Rescue.iso) ([PC that won't start](#rescue-a-pc-that-wont-start)) ·
[**Install on a Debian server**](#debian-server-command-line)

<sub>All files: <a href="https://github.com/flesheatingbug/Turbo-Button/releases/tag/latest">Latest build</a> · rebuilt automatically on every change</sub>

</div>

---

## Contents

- [How it works](#how-it-works)
- [See it in action](#see-it-in-action)
- [Quick start](#quick-start)
- [Rescue a PC that won't start](#rescue-a-pc-that-wont-start)
- [Debian server (command line)](#debian-server-command-line)
- [What it checks and fixes](#what-it-checks-and-fixes)
- [AI options (free ones too)](#ai-options-free-ones-too)
- [Safety](#safety)
- [Handy extras](#handy-extras)
- [Remote jobs and office PCs](#remote-jobs-and-office-pcs-your-own-relay)
- [Building it yourself](#building-it-yourself)
- [Troubleshooting](#troubleshooting)

---

## How it works

```mermaid
flowchart LR
    subgraph PC["Customer's PC — nothing installed"]
        A["TurboButton.exe / AppImage<br/>(run from USB)"]
        S["Customer screen<br/>live progress + QR"]
        A --- S
    end
    subgraph Phone["Your phone"]
        P["Turbo Button app<br/>AI keys stay here"]
    end
    AI["AI of your choice<br/>Claude · ChatGPT · Gemini · Ollama<br/>or built-in rules"]
    P -- "QR pairing · Wi-Fi<br/>token-protected" --> A
    P <-- "scan data → plan" --> AI
```

1. **Run** the agent on the customer's PC. It asks for admin rights, shows a QR code and opens a full-screen customer view.
2. **Scan** the QR code with the app. The PC scans itself automatically (read-only).
3. **Plan.** Tap **Quick plan** (built-in rules, no AI), or send the scan to an AI. You get findings and a list of proposed fixes.
4. **Fix.** Tick the fixes you approve and press Run. A restore point is made first, and the customer watches each step on their screen.
5. **Report.** Rescan for the before → after numbers, write the report (AI or basic) and share it.
6. **End.** The agent closes and removes everything it put on the PC.

Your AI keys never touch the customer's PC: they live encrypted on your phone.

---

## See it in action

<table>
<tr>
<td align="center" width="38%">
<img src="docs/media/demo-phone.gif" alt="Phone: connect, scan, quick plan, approve fixes, watch them run, write the report" width="300"><br>
<sub><b>On your phone:</b> connect → scan → Quick plan → approve → fix → report</sub>
</td>
<td align="center">
<img src="docs/media/demo-screen.gif" alt="Customer screen: waiting for the technician, then servicing the PC step by step" width="560"><br>
<sub><b>On the customer's PC:</b> what's being done and why, live</sub>
</td>
</tr>
</table>

<details open>
<summary><b>Screenshots</b></summary>
<br>

| Connect | Scan | Plan |
|:---:|:---:|:---:|
| <img src="docs/media/phone-connect.png" width="250"> | <img src="docs/media/phone-scan.png" width="250"> | <img src="docs/media/phone-plan2.png" width="250"> |
| Scan the QR code on the PC. Connect as many PCs as you like. | Hardware, health, security, junk, startup, hijacks… | Findings plus proposed fixes. Tick what you approve. |

| Fix | Before → After | Report |
|:---:|:---:|:---:|
| <img src="docs/media/phone-fix.png" width="250"> | <img src="docs/media/phone-beforeafter.png" width="250"> | <img src="docs/media/phone-report2.png" width="250"> |
| Jobs run one after another. Cancel any that haven't started. | Proof of the work for the customer. | Saved on the phone. Share it by email, WhatsApp, Drive… |

**The customer screen**

| Waiting for you | Working | Done |
|:---:|:---:|:---:|
| <img src="docs/media/screen-waiting.png" width="300"> | <img src="docs/media/screen-working.png" width="300"> | <img src="docs/media/screen-done.png" width="300"> |

**Four looks** (⚙ → Look)

| Green phosphor | Amber | Deep space | Modern |
|:---:|:---:|:---:|:---:|
| <img src="docs/media/theme-green.png" width="190"> | <img src="docs/media/theme-amber.png" width="190"> | <img src="docs/media/theme-deep.png" width="190"> | <img src="docs/media/theme-modern.png" width="190"> |

**The agent's console** (hidden once the customer screen opens)

<img src="docs/media/console.png" width="480">

</details>

<sub>Screenshots use the built-in demo mode with made-up data. No real customer was harmed.</sub>

---

## Quick start

### 1. Get the app on your phone

1. On your phone, download [**TurboButton.apk**](https://github.com/flesheatingbug/Turbo-Button/releases/download/latest/TurboButton.apk) and open it. Allow installs from your browser when Android asks.
2. Open Turbo Button. The **⚙** screen is where you pick an AI, if you want one (see [AI options](#ai-options-free-ones-too)). Quick plan works with no setup at all.

After that the app keeps itself up to date (see [App updates](#app-updates)).

### 2. Put the agent on a USB stick

Copy these to the stick:

- [**TurboButton.exe**](https://github.com/flesheatingbug/Turbo-Button/releases/download/latest/TurboButton.exe) for Windows 10/11
- [**TurboButton-x86_64.AppImage**](https://github.com/flesheatingbug/Turbo-Button/releases/download/latest/TurboButton-x86_64.AppImage) for Linux (any distro, 64-bit Intel/AMD). There are also plain [x86_64](https://github.com/flesheatingbug/Turbo-Button/releases/download/latest/TurboButton-linux-x86_64) and [arm64](https://github.com/flesheatingbug/Turbo-Button/releases/download/latest/TurboButton-linux-arm64) binaries.

### 3. On the customer's PC

**Windows:** double-click `TurboButton.exe` and say **Yes** to the admin prompt.

**Linux:** mark it executable once (right-click → Properties → Permissions → *Is executable*, or `chmod +x`), then double-click it. The desktop's normal password prompt asks for admin rights, and the customer screen opens with the QR code. There's no terminal to keep open: **closing the customer screen ends the session**.

From a terminal it runs right there, with the QR code and live log in the terminal:

```bash
chmod +x TurboButton-x86_64.AppImage
./TurboButton-x86_64.AppImage            # or add --console to keep the log in a terminal window
```

The phone and the PC need to be on the **same network** (Wi-Fi or LAN).

### 4. Pair and go

In the app, tap **Scan QR code** and point it at the PC's screen. The scan starts by itself. Follow the step bar at the top: **Scan → Plan → Fix → Report → End**.

<details>
<summary>Command-line options</summary>

| Option | What it does |
|---|---|
| `--no-update` | Don't check GitHub for a newer build on launch. |
| `--no-screen` | Don't open the customer screen. The QR code and log stay in the console. |
| `--headless` | For machines with no desktop. Stays in the terminal and prints the QR code, the web console link and the 6-digit relay code. See [Debian server](#debian-server-command-line). |
| `--console` | Keep the console window visible alongside the customer screen. On Linux, a double-clicked AppImage opens a terminal for it. |

</details>

---

## Rescue a PC that won't start

A small system that starts from a USB stick into a numbered text menu. It works offline: no Wi-Fi, phone or account. It runs on 64-bit Intel and AMD PCs, old (BIOS) and new (UEFI).

1. Copy [**TurboButton-Rescue.iso**](https://github.com/flesheatingbug/Turbo-Button/releases/download/latest/TurboButton-Rescue.iso) (about 300 MB) onto your [Ventoy](https://www.ventoy.net) stick, next to your other ISOs. Without Ventoy, write it to an empty stick with Rufus (choose *DD image*) or balenaEtcher.
2. Start the PC from the stick, usually by pressing F12, F11, F9 or Esc as it turns on.
3. Pick **TurboButton-Rescue.iso**, then type a number and press Enter.

| Choice | What it does |
|---|---|
| 1 Check why this PC won't start | Blue-screen codes, a damaged registry, missing start-up files, a stuck Windows update and failing drives. Changes nothing. |
| 2 Copy files to another drive | Copies a Windows or Linux user's files to a second USB drive or another disk. The stick you started from can't be used for this. |
| 3 Unlock an encrypted drive | BitLocker with its recovery key or password, or Linux LUKS with its password. |
| 4 Clear a forgotten password | Blanks the password of a local Windows or Linux account. It can't do this for a Microsoft account. |
| 5 Restore the Windows registry | From the backup Windows keeps, if there is one. Windows 10 and 11 stopped making them by default. |
| 6 Drive health | What each drive reports about itself, such as bad sectors and wear. |
| 7 Use the phone app | The same checks and fixes from the phone. This one needs a network cable; Wi-Fi isn't supported. |
| 8 Command line | A root shell with `testdisk`, `photorec`, `ddrescue` and others. |

It opens the PC's drives read-only, and asks before each change. The accounts and registry files are backed up next to the originals first. If Windows was hibernated or shut down with Fast Startup, it says so and asks before throwing that saved session away.

**Secure Boot** can stay on when the ISO is written straight to a stick. With Ventoy, a PC may show a blue "Verification failed" screen the first time: follow [Ventoy's steps](https://www.ventoy.net/en/doc_secure.html) or turn Secure Boot off. The first screen also has a memory test, which needs Secure Boot off.

It doesn't update itself. Download the ISO again for a newer one.

---

## Debian server (command line)

For a server with no desktop: scan it and fix it by typing commands over SSH. No phone needed, and no port is opened. It works on 64-bit Intel/AMD and ARM, on Debian, Ubuntu and other Linux distros.

### Install

```bash
sudo apt install -y curl
curl -fsSL https://raw.githubusercontent.com/flesheatingbug/Turbo-Button/main/install.sh | sudo sh
```

If your Debian has no `sudo`, run `su -` first and leave `sudo` out of every command here.

The [installer](install.sh) downloads the latest build, checks its SHA-256 checksum and puts one file in `/usr/local/bin/turbobutton`. It starts nothing in the background.

<details>
<summary>Install by hand instead</summary>

On ARM, use `TurboButton-linux-arm64` in place of `TurboButton-linux-x86_64`.

```bash
curl -fLO https://github.com/flesheatingbug/Turbo-Button/releases/download/latest/TurboButton-linux-x86_64
curl -fLO https://github.com/flesheatingbug/Turbo-Button/releases/download/latest/SHA256SUMS
sha256sum --check --ignore-missing SHA256SUMS
sudo install -m 755 TurboButton-linux-x86_64 /usr/local/bin/turbobutton
```

</details>

### Use

```bash
turbobutton scan        # check the server; changes nothing
turbobutton fix         # choose from the numbered fixes the scan found
```

It asks for your `sudo` password when it needs it, and asks again before it changes anything.

| Command | What it does |
|---|---|
| `turbobutton scan` | Health check: disks, memory, failed services, errors, updates, SSH and firewall. Ends with a numbered list of fixes. |
| `turbobutton fix` | Shows that list and asks which to run. `fix 1 3` runs those two. `fix all` runs everything except the ones marked *pick by number*, such as a restart. |
| `turbobutton update` | Installs system updates, then lists what's left to do. `update --check` only looks. |
| `turbobutton clean` | Shows how much caches, logs and old files take up. `clean pkg_cache journal` clears those two. |
| `turbobutton disk /var` | What's using the space in a folder. |
| `turbobutton check nginx` | Finds errors, services, processes and packages that match a word. |
| `turbobutton security` | Looks for malware and things that could steal data. `security full` scans every local drive for viruses. |
| `turbobutton actions` | Every single action, such as restarting a service or testing a drive. |
| `turbobutton run ACTION` | Runs one of them, for example `run service_restart name=nginx.service`. |
| `turbobutton help` | All commands and options. |

**In scripts:** add `--yes` to skip the questions and `--json` to get `scan`, `security`, `disk`, `check`, `run` or `actions` as JSON. The exit code is 0 when it worked, 1 when something failed and 2 when the command was wrong.

**If SSH drops:** a change that's already running, such as an update, carries on to the end. Ctrl+C has to be pressed twice to stop one.

For drive health on a physical server, also run `sudo apt install smartmontools`.

### Update or remove

```bash
sudo turbobutton self-update       # or run the installer again
sudo rm /usr/local/bin/turbobutton # remove it
```

The last scan's list and any backups it made (such as an old hosts file) are in `/var/lib/turbobutton`. Delete that folder too if you don't need them.

### Use the phone or web console with a server

```bash
sudo turbobutton serve
```

This prints a QR code for the phone and a link for the web console, and keeps running until you press Ctrl+C. To reach the server from anywhere, put your [relay's](#remote-jobs-and-office-pcs-your-own-relay) two lines in `/etc/turbobutton.conf`; it then also prints a 6-digit code for your relay's `/console`.

<details>
<summary>Keep it running as a service</summary>

Save this as `/etc/systemd/system/turbo-button.service`:

```ini
[Unit]
Description=Turbo Button agent
Wants=network-online.target
After=network-online.target

[Service]
ExecStart=/usr/local/bin/turbobutton serve
Restart=on-failure

[Install]
WantedBy=multi-user.target
```

Then start it and read the link or code:

```bash
sudo systemctl enable --now turbo-button
sudo journalctl -u turbo-button -n 60 --no-pager
```

Anyone with that link or code can control the server while the service runs. `sudo systemctl disable --now turbo-button` turns it off.

</details>

---

## What it checks and fixes

<details open>
<summary><b>🪟 Windows</b></summary>

**Stress test:** load the CPU (or CPU + RAM) hard for 1–5 minutes to shake out overheating, thermal throttling or instability — watches the temperature and clock speed and stops early at 97 °C. Read-only.

**Scan:** hardware and drive health (SMART, SSD wear, temperature), startup speed and what's slowing it down, blue screens with their likely cause, CPU and memory pressure, temperatures, junk files, startup apps, scheduled tasks, preinstalled bloat, installed programs, antivirus and Defender status, Windows Update status, restore points, problem devices, battery wear, and browser and network hijacks (search engine, extensions, forced policies, proxy, DNS, hosts file).

**Optional deep checks** (read-only, 10–30 min): pending Windows and driver updates, whether a newer Windows 11 version is out, outdated programs (winget), system-file and Windows-image corruption (SFC/DISM verify), file-system errors (CHKDSK online), a Defender quick scan, a data-theft check, and what's filling the disk.

**Fixes:**

| Area | Actions |
|---|---|
| Space | Temp files, update cache, delivery optimisation, crash dumps, browser caches, thumbnails, Recycle Bin, DISM component clean-up, hibernation |
| Speed | Startup apps, scheduled tasks, services, power plan, Fast Startup, TRIM/defrag |
| Junk | Remove preinstalled Store apps, uninstall trialware and "optimizer" programs |
| Antivirus & Office | Remove any third-party antivirus (McAfee, Norton, Avast, AVG, Kaspersky, ESET, Bitdefender…): silently where possible, otherwise its own uninstaller opens on the PC. Defender takes over after a restart. Remove any Microsoft Office (2007–2016, 2019/2021/2024, Microsoft 365) silently; Outlook data is kept |
| Privacy | Advertising ID, Start menu ads and suggestions, tailored experiences, Bing in Start, lock-screen tips, minimum telemetry |
| Repair | SFC, DISM RestoreHealth, CHKDSK (scheduled), memory test, reset Windows Update, network stack, Store, search index |
| Adware | Reset proxy, DNS and hosts; remove forced browser policies |
| Security | [Data-theft check](#malware-and-data-theft), Defender signature update, quick/full/offline scans, remove threats Defender found that are still on the PC |
| The customer's problem | Type what's wrong ("OneDrive won't sign in"): **Look into it** collects matching errors from the last week, the related programs, services and processes, and for sign-in problems the account state, clock, proxy and whether Microsoft's servers answer. The plan, deep checks and AI answers then put that problem first |
| Updates | Windows Update, driver updates (Windows Update plus Dell Command Update / Lenovo System Update / HP Image Assistant, installed for you on Dell and Lenovo), upgrade to the newest Windows 11 version (e.g. 25H2 → 26H2), upgrade an unsupported PC to Windows 11 past Microsoft's TPM/Secure Boot/CPU check (technician's choice; from a Windows 11 ISO for a no-TPM PC); in-place upgrade from an ISO keeping apps, with a language-match option for a different-language ISO (e.g. UK vs US), update all programs via winget |
| Finish | Restart or shut down the PC from your phone, with a countdown (or cancel it); End closes just the app on the PC |

</details>

<details>
<summary><b>🐧 Linux</b></summary>

**Scan:** distro, kernel, desktop and package manager; drive SMART health (with smartmontools: reallocated, pending and uncorrectable sectors, NVMe wear and media errors, temperature, power-on hours); disk space; failed services; slow boot units (`systemd-analyze blame`); kernel crashes, out-of-memory kills and disk I/O errors from the journal; app crash dumps; CPU, memory, swap and temperatures; battery wear; pending updates and the last update date; autostart apps; Flatpak/Snap apps; firewall, SSH and services listening on the network; browser extensions, forced browser policies and the hosts file; Snapper/Timeshift snapshots.

**Deep checks:** pending package, Flatpak and firmware updates; disk usage; a short SMART self-test on each drive; a data-theft check; a virus scan if ClamAV is installed.

**Fixes:**

| Area | Actions |
|---|---|
| Safety | Snapper/Timeshift snapshot before the first change |
| Space | Package cache, journal (keeps 4 weeks/200 MB), app caches, thumbnails, crash dumps, old temp files, Trash, orphaned packages, unused Flatpak runtimes |
| Updates | pacman, apt, dnf or zypper, plus Flatpak, Snap and firmware (fwupd) |
| Speed | Disable autostart apps (by a per-user override, so the system file is untouched); restart, enable or disable services; TRIM |
| Health | SMART self-test, clear failed-service markers |
| Stress test | Load the CPU (or CPU + RAM) for 1–5 min to find overheating, throttling or crashes; watches temperature and stops at 97 °C |
| Drive test | Read-only surface scan of each HDD/SSD to find bad sectors and slow regions SMART can miss (quick or full) |
| Security | [Data-theft check](#malware-and-data-theft), install ClamAV, quick/full virus scan, quarantine an infected file |
| Adware | Reset the hosts file, remove forced browser policies (backups go in `/var/lib/turbobutton/backups`) |
| Finish | DNS flush, restart or shut down the PC from your phone with a countdown |

The app spots a Linux PC by itself and switches to Linux rules, AI instructions and deep checks.

</details>

### Malware and data theft

On the phone these are on the **Scan** tab, and in the web console under **Security**. Both scans are read-only.

**Malware scan.** Windows uses Microsoft Defender. If another antivirus has switched Defender off, start the scan in that program. Linux uses [ClamAV](https://www.clamav.net/), which Turbo Button installs from the distro's own packages when you ask for a scan. It needs about 1.5 GB of free memory and skips files over 200 MB. An infected file can be moved to quarantine, one at a time; system files are never moved.

**Data-theft check.** Looks for things that could steal passwords, files or logins:

| | Windows | Linux |
|---|---|---|
| Programs | Unsigned ones running from temporary folders, ones posing as part of Windows | Ones running from temporary folders, remote shells, ones reading the keyboard, the network traffic or the browser's saved logins |
| Start-up | Scrambled or downloading commands in startup, tasks and services; WMI, swapped programs, AppInit | The same kind of commands in cron, services, autostart and shell files; forced libraries; unknown setuid programs |
| Logins | Commands pasted into Win+R by fake "prove you're human" pages, stored passwords, password filters | Extra administrator accounts, unknown login modules, SSH keys, keys other accounts can read |
| Spying | Spyware, monitoring and remote-access software | Keyloggers, monitoring and remote-access software |
| Browser | Extensions from outside the store, and which ones can read every website | The same |
| Other | Added certificates, Defender exceptions, folders shared with everyone, programs disguised as documents | Added certificates |

It says where something is and why it matters, and never copies passwords, commands or the names of password files into the results. It knows common signs, so a clean result doesn't prove that a PC is clean. Some findings are normal: ad blockers read every website, and companies add certificates.

<details>
<summary>Put a quarantined file back (Linux)</summary>

Quarantined files are in `/var/lib/turbobutton/quarantine`. The `.json` file next to each one says where it came from.

```bash
sudo cat /var/lib/turbobutton/quarantine/*.json
sudo install -m 644 /var/lib/turbobutton/quarantine/NAME.quarantined /where/it/was
```

</details>

---

## AI options (free ones too)

Choose under **⚙ → AI**. Every option is optional.

| Option | Cost | Privacy | Set up |
|---|---|---|---|
| ⚡ **Quick plan** | Free, offline | Nothing leaves the phone | Nothing: built-in rules |
| 📤 **Send to your AI app** | The Claude/ChatGPT plan you already have | Goes to your AI app | Tap the button, pick Claude or ChatGPT in the share sheet and send. On the reply, tap **Share → Turbo Button**. |
| 🏠 **Ollama** on your own server | Free | Stays on your hardware | Base `http://<server>:11434`, a model such as `qwen3.5:9b`. Away from home, reach it with Tailscale or WireGuard. |
| ✨ **Google Gemini** | Free tier (rate-limited) | Weaker free-tier data terms | Key from aistudio.google.com/apikey |
| 🔀 **OpenRouter** free models | Free (about 50 requests/day) | Free endpoints may log | Key from openrouter.ai, model `openrouter/free` |
| 🧠 **Claude / OpenAI API** | Pay per use | Provider's API terms | Key from the provider's console |

The report also has a **Basic report (no AI)** button. It builds the report from the work log and the Quick plan findings.

---

## Safety

- ✅ **Nothing happens without you.** Every change is approved on the phone, and anything risky is marked "ask the customer".
- 🛟 **Undo point first.** A restore point (Windows) or snapshot (Linux, if one is set up) is made before the first change.
- 🛡 **Security is never weakened.** It won't touch Defender, the firewall, Windows Update, UAC, core services or (on Linux) systemd, the display manager, NetworkManager, polkit or AppArmor/SELinux. Drivers and runtimes can't be uninstalled, Microsoft Defender can never be removed, and antivirus or Office removal always asks first. The one Windows Update setting it ever sets is a temporary version target while upgrading Windows 11, removed straight afterwards; PCs managed by WSUS or Intune are left alone, and Microsoft's compatibility holds are never bypassed.
- 🏢 **Business PCs are left alone.** Proxy, DNS and browser-policy resets are never proposed on domain-joined PCs.
- 💾 **Backups.** The hosts file and browser policies are backed up before they're reset.
- 🔐 **Locked to your phone.** The agent only accepts requests carrying the session key from the QR code. The customer screen only answers the PC itself.
- 💤 **Stays awake.** While a session runs, the PC won't sleep and the screen won't turn off or lock (on Linux, closing a laptop's lid doesn't suspend it either). Normal power settings come back when the session ends.
- 🧹 **Leaves no trace.** When the session ends, the agent closes its firewall rule and deletes its temporary files.

---

## Handy extras

<details>
<summary><b>📱 Several PCs at once</b></summary>

On the **PCs** tab, tap **Scan QR code** for each PC. Each one keeps working in the background, the list shows live status, and the name in the header switches between them. Everything is saved on the phone, so closing the app loses nothing, and a PC that drops off the network reconnects by itself.

</details>

<details>
<summary><b>🔁 Restarts and coming back later</b></summary>

- **Restarts that Turbo Button starts** (Windows): it saves the session and reopens by itself after you log back in. The phone reconnects, and the before scan and work log carry on. The few files it needs while the restart is pending live in `C:\ProgramData\TurboButton` and are removed when it reopens.
- **Coming back later** (the next day, or after a restart you didn't start): run the agent again and scan the new QR code. The app recognises the PC and offers to continue the job, with the original before scan, plan, work log and report details. Unfinished jobs are kept for 14 days.

</details>

<details>
<summary><b>🖥 The customer screen</b></summary>

A full-window view on the PC in the same retro style. It shows the QR code until you connect, then what's being done and why, a progress bar, completed fixes, space freed, elapsed time, and a "please don't turn off" warning while work runs. The QR code stays up so you can reconnect, or add the PC from another phone. **Closing it ends the session** (except during a restart Turbo Button started). It needs Edge or Chrome on Windows (the console stays visible without one). On Linux it uses Chromium, Chrome, Brave, Edge or Vivaldi in an app-style window, or a tab in the default browser. If that window crashes, the screen reopens by itself in the next browser, or in a tab. If no screen can be opened when the AppImage was double-clicked, it shows an error and closes rather than running invisibly.

</details>

<details>
<summary><b>🔔 Notifications</b></summary>

With the app in the background, the phone tells you when a scan finishes, when all fixes on a PC are done (with how many failed and how much space was freed), when something needs you at the PC (like an antivirus uninstaller waiting for clicks), or when a PC drops off mid-job. While jobs run, a quiet "Working on…" notification keeps the app awake so alerts still arrive with the screen off. Turn them off under **⚙ → Notifications**.

</details>

<details>
<summary><b>⬆ Agent updates (Windows and Linux)</b></summary>

When it starts, the agent checks the Latest build on GitHub (5-second limit, so no internet just means it carries on). If there's a newer build, it downloads it, checks it against the published SHA-256 checksum, puts it in place of the old file (so the copy on your USB stick stays current) and restarts itself. If the stick is read-only, it runs the new build from a temporary copy instead. Skip it with `--no-update`.

</details>

<details id="app-updates">
<summary><b>⬆ App updates</b></summary>

The app checks the [Latest build](https://github.com/flesheatingbug/Turbo-Button/releases/tag/latest) when it opens (at most every 6 hours) and twice a day in the background, with a notification. It asks before downloading, then hands the APK to Android's installer. Turn it off or check by hand under **⚙ → App updates**. The first time, Android asks you to allow Turbo Button to install apps.

</details>

---

## Remote jobs and office PCs (your own relay)

On the same Wi-Fi the phone talks to the PC directly. For everything else (a customer you're helping over remote desktop, or PCs at your office) you can run your own **turbo-relay** server. No third-party service is involved.

```mermaid
flowchart LR
    P["📱 Phone app"] -- "HTTPS" --> R["turbo-relay<br/>(your server, behind<br/>Nginx Proxy Manager)"]
    A["🖥 TurboButton on the PC"] -- "connects out over HTTPS<br/>(no open ports at the PC)" --> R
```

- **End-to-end encrypted.** Requests and answers are sealed (AES-256-GCM) with a key that only the phone (from the PC's QR code) and the PC have. The relay just passes sealed boxes along: it can't read scans or send commands, even if the server were compromised.
- **Locked down.** The relay's web page needs a password **and** a code from an authenticator app. Phones are paired from that page by QR code (and can be removed there). Only agents with your relay key can connect.
- **Only while it runs.** A PC is reachable only while Turbo Button is open on it. Close it and it's gone.

<img src="docs/media/relay-dashboard.png" width="460" alt="The relay's web page: connected PCs, paired phones and agent setup">

### Set up the relay

1. On your server, get the `relay` folder from this repo (`docker-compose.yml` and `.env.example`). Copy `.env.example` to `.env` and set `APPDATA`, `PORT`, `PUBLIC_URL`, `PUID`/`PGID`.
2. `mkdir -p $APPDATA/turbo-relay && chown PUID:PGID $APPDATA/turbo-relay`, then `docker compose up -d`. It pulls the ready-made image `ghcr.io/flesheatingbug/turbo-relay` (amd64 and arm64).
3. In **Nginx Proxy Manager**, add a proxy host for your domain (for example `turbo.example.com`) → the server's IP and `PORT`. Turn on **Websockets Support** and **Block Common Exploits**, and request an SSL certificate with **Force SSL**.
4. Open `https://turbo.example.com`. Get the one-time setup code with `docker logs turbo-relay`, choose a password and scan the sign-in QR code with your authenticator app (Aegis, 2FAS, Google Authenticator, Bitwarden…).
5. Tap **Pair a phone**. In the app go to **⚙ → Relay server → Pair with relay** and scan it.

Not using Docker? The release also has `turbo-relay-linux-x86_64` / `-arm64`: run it with `CONFIG_DIR=/path LISTEN=:8085 PUBLIC_URL=https://…`.

### Point the agents at it

**Easiest:** on the relay's page, **Agent setup → Download** gives you TurboButton.exe with your relay built in (or an office-PC copy with standby on, or a Linux zip with the AppImage and its conf). Nothing else to copy, and it keeps the settings when it updates itself. If you make a new relay key, download again.

Or by hand: **Agent setup** shows two lines. Save them as `turbobutton.conf` **next to TurboButton.exe / the AppImage** on your USB stick (a conf file overrides built-in settings):

```
relay=https://turbo.example.com
relaykey=…
```

The agent then connects to the relay as well as the local network, and its QR code includes the relay. Scan it as usual: the app uses Wi-Fi when it can and the relay when it can't (the PC list shows "via relay").

- **Remote desktop jobs:** connect with your remote desktop tool, run Turbo Button on the customer's PC and scan the QR code off your own monitor. Everything else works as normal.
- **Office PCs:** add `standby=yes` to their `turbobutton.conf`. Scan the QR code once; after that, whenever Turbo Button is running on that PC it shows under **Office PCs (relay)** on the PCs tab with a **Connect** button, from anywhere. Standby keeps one small file (`standby.json` in `C:\ProgramData\TurboButton` or `/var/lib/turbobutton`) so the pairing survives restarts. Delete it to unpair.
- Options: `--relay URL`, `--relay-key KEY`, `--standby`, `--no-relay`.

**Lost access?** Stop the container and delete `relay.json` in its config folder to start fresh. Phones and agents then need pairing and the new key again.

## Building it yourself

Every push to `main` is built by GitHub Actions. The build vets and tests the code, runs a real Linux scan, then publishes the APK, EXE, AppImage and Linux binaries to the **Latest build** release.

<details>
<summary><b>Signing key (for in-app updates)</b></summary>

The Android signing key is stored encrypted in the repo (`android/app/turbobutton.keystore.enc`). Add its passphrase once as a repository secret named `TURBO_KEYSTORE_PASS` (**Settings → Secrets and variables → Actions**). Every build is then signed with the same key, so updates install over each other. Without the secret, builds are signed with a throwaway key, and the app warns you instead of failing to install.

</details>

<details>
<summary><b>Local builds</b></summary>

```bash
# Windows agent (from any OS)
cd agent && GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o TurboButton.exe .

# Linux agent (static)
cd agent && CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o turbobutton .

# Android app (needs the Android SDK)
cd android && ./gradlew assembleRelease
```

**Demo mode** (no real PC needed; this is how the screenshots were made):

```bash
cd agent && TURBO_MOCK=1 TURBO_MOCK_DELAY=1500 TURBO_MOCK_NAME=CUSTOMER-PC go run .
```

</details>

<details>
<summary><b>Project layout</b></summary>

```
agent/            Go agent: one file, no dependencies
  web/            the control page (shared by the app and phone browsers) and the customer screen
  scripts/        PowerShell scripts for Windows scans and fixes
  linux_*.go      the native Linux scan and fixes
  cli_*.go        the Linux command line
  rescue*.go      the rescue menu for a PC that won't start
android/          the companion app (a WebView plus a small native bridge)
packaging/linux/  AppImage launcher and desktop file
packaging/rescue/ builds the rescue ISO, and tests it in a virtual machine
install.sh        installs the command line on a server
relay/            turbo-relay server (Go, Docker): web page, phone pairing, encrypted forwarding
docs/media/       README screenshots and clips
```

</details>

---

## Troubleshooting

<details>
<summary><b>The phone can't connect</b></summary>

- The phone and the PC must be on the same network. Guest Wi-Fi and "client isolation" block it.
- The agent adds a firewall rule for its port (47800) itself. Third-party firewalls may still ask, or block it.
- On a VPN? Turn it off on one side, or use the address under the QR code.

</details>

<details>
<summary><b>"Couldn't read that reply" after sharing from an AI app</b></summary>

Make sure the AI replied in the chat itself, not in a canvas, artifact or file, then share that reply back. If the message says it found your own request instead of a reply, share the AI's answer rather than your prompt.

</details>

<details>
<summary><b>The update won't install</b></summary>

If the installed app was signed with a different key (builds from before the permanent key), uninstall it once and install the latest APK. Share any reports you want to keep first. Later updates install normally.

</details>

<details>
<summary><b>Linux: "Program crashed" in a terminal (builds before 0.9.2)</b></summary>

Older builds opened a terminal when double-clicked, and closing that terminal or pressing Ctrl+C killed the launcher. Update to the latest AppImage: it doesn't need a terminal, and Ctrl+C or closing one now ends the session cleanly.

</details>

<details>
<summary><b>Linux: nothing happens after the password prompt</b></summary>

Run it from a terminal (`./TurboButton-x86_64.AppImage`) to see the log. If the AppImage won't start at all, your distro may be missing FUSE 2: install `fuse2` (Arch/CachyOS) or `libfuse2` (Debian/Ubuntu), or use the plain `TurboButton-linux-x86_64` binary instead.

</details>

<details>
<summary><b>Linux: drive health says "unknown"</b></summary>

Install `smartmontools` (`pacman -S smartmontools`, `apt install smartmontools`, and so on) and rescan.

</details>

---

<div align="center">
<sub>Tested so far: the Linux agent on Ubuntu and CachyOS (KDE), the Android app on a real phone, and the Windows agent in a simulated setup. Please report anything odd on real Windows PCs.</sub>
</div>
