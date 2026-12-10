# Provisión SSH para CI/CD de RMM (`ci/provision/`)

Prepara un Windows limpio para el flujo CI sobre SSH: instala **OpenSSH Server**
(a nivel de sistema), crea el usuario local **RMMCICD** en **Administrators**
(resuelto por SID `S-1-5-32-544`, válido en Windows localizado) y vincula una
clave pública SSH con las ACL estrictas que exige el sshd de Windows.
Idempotente: se puede re-ejecutar sin efectos secundarios.

Empareja con [`ci/remote/agent-smoke.ps1`](../remote/agent-smoke.ps1) (se ejecuta
en el objetivo vía SSH). El controlador Linux `ci/run-target.sh` está **pendiente**
(diseño: `docs/design/ci-cd-ssh-windows.md` §8/P0 — aún sin escribir; backlog
PT-2/PT-4).

## Uso (PowerShell elevado en el objetivo)

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File .\enable-rmm-ssh.ps1 -PublicKeyFile controller.pub
```

Opcional: `-SetPassword (ConvertTo-SecureString '...' -AsPlainText -Force)`,
`-Port`, `-KeyType`, `-UserName`. Sin `-SetPassword` y con usuario nuevo se genera
una contraseña aleatoria mostrada **una sola vez** (no se guarda en ningún sitio):
el sshd de Windows rechaza cuentas sin contraseña incluso con autenticación por
clave pública.

## Notas de seguridad

- La clave pública nunca se codifica en el script ni en el ISO: se pasa por
  parámetro o fichero.
- `PasswordAuthentication no`: solo autenticación por clave pública.
- La cuenta se une a `Administrators`: los inicios SSH de usuarios administradores
  reciben un token elevado, necesario para el arnés de humo de CI.
- `administrators_authorized_keys` con ACL estricta (SYSTEM + Administrators +
  usuario dueño); cualquier otra ACL desactiva la auth por clave en silencio.
- Requiere Windows 10 1809+ / Server 2019+ y Windows Update accesible (o
  `Add-WindowsCapability -Source` con medio de instalación).
- Si cambias `-Port`, la regla de firewall se ajusta automáticamente, pero
  revisa el NAT/red del objetivo.

## Reconstruir el ISO

Linux (Debian/Ubuntu: `sudo apt-get install -y xorriso`; Alpine:
`apk add xorriso-tools`; Arch/CachyOS: `pacman -S xorriso`), desde la raíz del
repo:

```sh
stage=$(mktemp -d)
cp ci/provision/enable-rmm-ssh.ps1 ci/provision/README.md "$stage"/
xorriso -as mkisofs -J -R -V RMMPROV -o ci/provision/rmm-ssh-provision.iso "$stage"
# verificar:
xorriso -indev ci/provision/rmm-ssh-provision.iso -toc
out=$(mktemp -d)
xorriso -osirrox on -indev ci/provision/rmm-ssh-provision.iso -extract / "$out"
diff "$out/enable-rmm-ssh.ps1" ci/provision/enable-rmm-ssh.ps1 &&
diff "$out/README.md" ci/provision/README.md && echo ISO-OK
rm -rf "$stage" "$out"
```

Windows (ADK "Deployment Tools", prompt elevado de *Deployment and Imaging Tools
Environment*): copia `enable-rmm-ssh.ps1` y `README.md` a `C:\rmm-iso-stage` y
ejecuta:

```bat
oscdimg -n C:\rmm-iso-stage C:\rmm-ssh-provision.iso
```