---
name: vm-env-control
description: Control the Windows VM lab at /home/ivan/vmware (libvirt session VMs, qcow2 disks in ~/VirtualMachines): start/stop/status, guest-agent commands, merging ephemeral-disk changes into base images, and restoring VMs to brand-new state from the original VMware files.
---

# VM Lab Control

This project holds a lab of six Windows VMs, converted from VMware images and running under **libvirt (session connection, `qemu:///session`)**. Use this skill whenever the user asks to manage the VMs, run commands inside them, persist or discard their changes, or reset them.

## Environment layout

| Component | Path |
|---|---|
| Original VMware files (read-only source!) | `/home/ivan/vmware/<VM name>/` (`.vmx`, `.vmdk`) |
| Live qcow2 disks | `/home/ivan/VirtualMachines/*.qcow2` |
| Domain configs (one file per VM) | `~/.config/libvirt/qemu/*.xml` |
| Ephemeral overlays (while a VM runs) | `/home/ivan/VirtualMachines/<image>.qcow2.TRANSIENT-<domain>` |
| virtio-win driver ISO | `/home/ivan/Descargas/virtio-win-0.1.302.iso` |
| This skill + `vmexec` wrapper | `/home/ivan/Proyectos/RMM/.agents/skills/vm-env-control/` |

## The VMs

| Domain name (exact, has spaces!) | vCPU / RAM | Special |
|---|---|---|
| `Windows 10 x64` | 4 / 4 GB | |
| `Windows 11 x64` | 8 / 8 GB | UEFI + Secure Boot + emulated vTPM (`swtpm`) |
| `Windows Server 2019` | 4 / 4 GB | |
| `Windows Server 2022` | 4 / 8 GB | |
| `Windows Server 2022 core` | 4 / 8 GB | |
| `Windows Server 2025` | 4 / 8 GB | |

All VMs: q35 + OVMF UEFI, SATA disk bus, `e1000e` NIC on NAT network `default`, qemu guest agent channel, and an **ephemeral disk** (`<transient/>` in each config).

## Sandbox constraints (important)

- The agent sandbox **cannot connect to the libvirt daemon socket**. Run all `virsh` commands with `unsandboxed: true`.
- Writing to `~/.config/libvirt/qemu/` or `/home/ivan/VirtualMachines/` requires a write-permission request (`fs_write_paths`); the user may deny it — never retry the same denied write without asking.
- No `sudo` (no-new-privs). Host-level fixes (e.g. `/etc/qemu/bridge.conf`) must be handed to the user as commands to run.
- Domain names contain spaces: always quote them, and never word-split `virsh list --name` output with `for ... in $(...)`; use `while IFS= read -r`.

## Controlling the VMs

Always target the session connection: `virsh -c qemu:///session <cmd>`.

```bash
virsh -c qemu:///session list --all                       # states
virsh -c qemu:///session start 'Windows 11 x64'           # boot
virsh -c qemu:///session shutdown 'Windows 11 x64'        # ACPI clean shutdown (preferred)
virsh -c qemu:///session destroy 'Windows 11 x64'         # hard power-off (only if hung)
virsh -c qemu:///session suspend|resume 'Windows 10 x64'  # pause/unpause
virsh -c qemu:///session domstate 'Windows 10 x64'        # running | shut off (Spanish locale: apagado)
```

Console access is via virt-manager (SPICE); `virsh console` is useless for Windows guests.

### Guest agent (executing commands inside a VM)

All VMs run qemu-ga. **Always use the `vmexec` wrapper** that ships next to this SKILL.md (invoke it by its full path, e.g. `/home/ivan/Proyectos/RMM/.agents/skills/vm-env-control/vmexec`, run unsandboxed) instead of raw `virsh qemu-agent-command` — it handles JSON quoting, pid polling, and base64 decoding, and is far cheaper in tokens:

```bash
VMX=/home/ivan/Proyectos/RMM/.agents/skills/vm-env-control/vmexec
"$VMX" --list                                    # running VMs
"$VMX" --ping 'Windows 10 x64,Windows 11 x64'    # agent health check
"$VMX" 'Windows 10 x64' echo hello               # cmd.exe /c ...
"$VMX" 'Windows 10 x64,Windows Server 2019' hostname   # several VMs (comma-separated)
"$VMX" 'Windows 10 x64' -p '$PSVersionTable.PSVersion.ToString()'  # PowerShell
"$VMX" 'Windows 10 x64' --timeout 120 'some slow command'
```

Output format: `== <vm> (exit N)` followed by stdout (and `[stderr]` if any). Wrapper exit status is 0 only if every VM command exited 0. Quote the whole VM list as one argument; quote the command as one argument if it contains shell metacharacters (`&`, `|`, `>`, quotes).

Raw fallback (only if the wrapper breaks): `guest-exec` returns a pid; poll `guest-exec-status` with it (`out-data`/`err-data` are base64).

If ping reports NOT CONNECTED, the guest-side service is missing/not running (check the `state` attribute in `dumpxml` channel output); fix it inside the guest with the virtio-win ISO tools.

### Editing VM configuration

Use `virt-xml '<domain>' --edit ...` for supported options. Note: `virt-xml` **cannot** set the disk `transient` flag — that requires editing the VM's XML file in `~/.config/libvirt/qemu/` directly, then reloading it with `virsh -c qemu:///session define <file>` so the running daemon picks up the change.

## Ephemeral disks: persisting runtime changes

Every disk has `<transient/>`: libvirt runs the VM on an overlay `<image>.qcow2.TRANSIENT-<domain>` and **deletes it (discarding all changes) at clean shutdown**. There is no in-place "commit" command; to persist changes you must merge the overlay manually:

1. Verify the VM is running and the overlay exists: `ls '/home/ivan/VirtualMachines/<image>.qcow2.TRANSIENT-<domain>'`.
2. Pause: `virsh -c qemu:///session suspend '<domain>'`, wait ~2 s.
3. Copy the overlay to `<image>.qcow2.MERGE-TMP` (check its `backing file` with `qemu-img info`).
4. Resume, then `virsh -c qemu:///session shutdown '<domain>'` and wait for `shut off` — libvirt then deletes its overlay.
5. `qemu-img commit '<image>.qcow2.MERGE-TMP'` — merges into the base image in place (only safe while the VM is off!).
6. Remove the leftover `.MERGE-TMP` file and verify: `qemu-img check '<image>.qcow2'`.

Rules:
- Never `commit`/`convert` an image (or overlay) that a running VM has open.
- The `<transient/>` flag stays in the config; after merging, the next boot's overlay simply stacks on the updated base.
- Changes made in a session that ends **without** this procedure are lost. If the user wants changes kept, do this before shutdown.
- Snapshots/checkpoints/migration are incompatible with transient disks.

Merged so far (as of 2026-12-17): `Windows Server 2022`, `Windows 11 x64`.

## Restoring a VM to brand new

Three levels, from softest to hardest:

### 1. Discard current-session changes (instant)
Shut the VM down cleanly (`virsh shutdown`). The transient overlay is deleted and the VM returns to its **base image** state. Use `destroy` only if shutdown hangs — same effect, dirtier.

### 2. Revert to the original converted state (re-convert from VMware source)
The original VMware disks in this project are untouched and are the factory-fresh source. With the target VM **shut off**:

```bash
qemu-img convert -p -f vmdk -O qcow2 \
  '/home/ivan/vmware/<VM folder>/<disk>.vmdk' \
  '/home/ivan/VirtualMachines/<VM name>.qcow2'
```

Source disks per VM:

| VM | Source vmdk |
|---|---|
| Windows 10 x64 | `Windows 10 x64/Windows 10 x64-000001.vmdk` (snapshot delta — gives state as of conversion; use `Windows 10 x64.vmdk` for the pre-snapshot state instead) |
| Windows 11 x64 | `Windows 11 x64/Windows 11 x64.vmdk` |
| Windows Server 2019 | `Windows Server 2019/Windows Server 2019.vmdk` (split extents followed automatically) |
| Windows Server 2022 | `Windows Server 2022/Windows Server 2022.vmdk` |
| Windows Server 2022 core | `Windows Server 2022 core/Windows Server 2022 core.vmdk` |
| Windows Server 2025 | `Windows Server 2025/Windows Server 2025.vmdk` |

Then verify with `qemu-img check`. This wipes any merged changes (Server 2022 and Windows 11 currently have session changes baked into their bases) and restores the exact VMware state.

### 3. Full teardown
```bash
for f in ~/.config/libvirt/qemu/*.xml; do
  virsh -c qemu:///session undefine "$(grep -oP '(?<=<name>)[^<]+' "$f")"
done
rm /home/ivan/VirtualMachines/*.qcow2*   # images and any stale overlays
```
Never delete or modify anything under `/home/ivan/vmware/*/` — those VMware originals are the only factory-fresh backup.

## Known pitfalls

- **Windows 11 vTPM**: the emulated TPM is fresh state; VMware TPM state was not portable. If BitLocker was TPM-sealed, the guest asks for a recovery key.
- **Bridged networking** fails unless the bridge is whitelisted in `/etc/qemu/bridge.conf` (root required); the ACL must `allow` the exact bridge name. NAT (`default`) needs no ACL entry.
- **No `/dev/kvm` was visible from the sandbox**; if QEMU falls back to TCG, guests boot very slowly — check `ls /dev/kvm` in a normal session.
- Domain state strings are locale-dependent (Spanish: `apagado`, `suspendido`, `continúo`...) when parsing `virsh` output in scripts.
