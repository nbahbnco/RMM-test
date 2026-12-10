# Provisión SSH para CI/CD de RMM (`ci/provision/`)

Prepara un Windows limpio para el flujo CI sobre SSH. **Consciente de reinicios
y en dos fases**: lo que se puede instalar sin reboot se instala en el primer
paso; lo que necesita un reboot (payload de la capability pendiente de
materializar, servicio no registrado, fallo al arrancar sshd) queda **stageado
como fase 2** y se completa solo tras el siguiente arranque.

1. Instala **OpenSSH Server** a nivel de sistema (capability `OpenSSH.Server`;
   requiere Windows 10 1809+ / Server 2019+). Algunos builds **no colocan**
   `C:\ProgramData\ssh\sshd_config` — eso NO es un caso de reboot: el script
   escribe un `sshd_config` mínimo propio (el paso 6 añade las directivas de RMM
   CI y el bloque `Match Group administrators` obligatorio para que
   `administrators_authorized_keys` funcione con usuarios admin).
2. Instala **PowerShell 7 (`pwsh`)** desde los releases oficiales de GitHub (ZIP
   portable, verificado contra el `hashes.sha256` del release; si la API de
   GitHub no es alcanzable, usa la versión fijada `7.7.1` con su hash) y añade
   su directorio al PATH de máquina.
3. Cuenta para el acceso SSH — **por defecto el Administrador integrado**,
   detectado por **SID** (terminación `-500`) y **renombrado a `-UserName`
   (default `RMMCICD`)**: así toda la flota expone la misma interfaz `ssh`
   estable, independientemente del idioma de Windows (`Administrador` /
   `Administrator` / … da igual). Se habilita si está deshabilitado y está
   exento del filtrado UAC remoto (token elevado sin tocar el registro). Si
   `RMMCICD` ya existe con otro SID, se omite el rename (con aviso) y el ssh
   usa el nombre detectado. Su contraseña se resetea a la aleatoria de un solo
   uso. Con `-CreateUser` se usa en cambio una cuenta dedicada (`-UserName`,
   miembro de **Administrators** resuelto por SID `S-1-5-32-544`); como el
   login SSH es un logon de red, esa ruta fija `LocalAccountTokenFilterPolicy=1`
   para que su token no salga filtrado (no elevado). La contraseña **siempre**
   se genera aleatoria (una sola vez: consola o log de fase 2) porque la
   cuenta solo se usa por SSH.
4. Vincula la **clave pública del controlador CI** (embevida en el script) en
   `C:\ProgramData\ssh\administrators_authorized_keys` con las ACL estrictas que
   exige el sshd de Windows (SYSTEM + Administrators + dueño).
5. Configura `sshd`: `PubkeyAuthentication yes`, `PasswordAuthentication no`,
   puerto configurable, regla de firewall y reinicio del servicio. El shell
   por defecto (`pwsh`, fallback Windows PowerShell 5.1) se fija **vía
   registro** `HKLM\SOFTWARE\OpenSSH\DefaultShell`, NO vía `sshd_config`: una
   keyword no reconocida ahí hace que sshd se niegue a arrancar. Antes de
   reescribir se respalda el `sshd_config` actual (`*.rmm-bak`); si sshd falla
   al arrancar con la config nueva, se recogen diagnósticos (`sshd -t`,
   listeners del puerto, host keys), se restaura el respaldo y se reintenta —
   un rewrite malo nunca deja el SSH irrecuperable. Las directivas gestionadas
   se escriben **siempre en el contexto global**, nunca dentro de un bloque
   `Match` (un bloque `Match` se extiende hasta EOF y limitaría su alcance).

Idempotente: se puede re-ejecutar. **El reinicio de sshd al final puede cortar la
propia sesión SSH que ejecuta el script** — si ocurre, reconecta y re-ejecuta.

Empareja con [`ci/remote/agent-smoke.ps1`](../remote/agent-smoke.ps1) (se ejecuta
en el objetivo vía SSH). El controlador Linux `ci/run-target.sh` está **pendiente**
(diseño: `docs/design/ci-cd-ssh-windows.md` §8/P0 — aún sin escribir; backlog
PT-2/PT-4).

## Fases y reinicios (two-phase)

- **Fase 1**: la ejecución normal. Si detecta que hace falta un reboot
  (`RestartNeeded=True` de la capability, `sshd.exe` aún sin materializar,
  servicio `sshd` no registrado, o sshd no arranca tras configurarlo):
  registra la tarea programada **`RMMProvisionPhase2`** (disparo ONSTART,
  usuario SYSTEM, nivel más alto), que re-ejecuta este mismo script con
  `-Phase2` (+ los parámetros originales: `-CreateUser`, `-UserName`, `-Port`,
  `-PwshVersion`, `-PublicKeyFile`), y **sale con código 3010**.
- **Fase 2**: tras el siguiente arranque, la tarea ejecuta el script como
  SYSTEM. Al terminar **se elimina a sí misma**; si falla, la tarea persiste y
  se reintenta en el siguiente arranque.
- **Reboot**: el script NO reinicia solo por defecto. Con **`-AutoReboot`**
  reinicia inmediatamente (`Restart-Computer -Force`) tras stagear. Sin él,
  reinicia cuando quieras (`Restart-Computer`) — la fase 2 se encargará.
- **Log de la fase 2**: como SYSTEM no tiene consola, todo se transcribe a
  `%ProgramData%\RMM\enable-rmm-ssh-phase2.log` (directorio con ACL restringida
  a SYSTEM + Administrators). **Contiene la contraseña de un solo uso generada
  automáticamente** — trátalo como sensible y bórralo después de verificar el
  acceso.
- **Importante**: deja el script en una ruta estable (p.ej. `D:\enable-rmm-ssh.ps1`):
  la fase 2 se re-ejecuta desde ` $PSCommandPath` de la fase 1.
- Edge: si pasas `-SetPassword` y el provisioning se stagea, la fase 2 no puede
  recibir el `SecureString` por línea de comandos; generará una contraseña
  aleatoria (quedará en el log de fase 2).

Códigos de salida: **0** = aprovisionado · **1** = sshd rechazó la config
nueva (respaldo restaurado y SSH arriba con la config anterior; ver
 diagnósticos) · **3010** = stageado, reboot pendiente.

## La clave del proyecto

- Par ed25519 generado para este proyecto. La clave **pública** está embevida en
  el script (comentario `rmm-ci-controller`, fingerprint
  `SHA256:Q+ANLXOrqWZf2mDimJDMRzbMlFQ0eAnP6DqN9toIeOg`); puede sustituirse con
  `-PublicKeyFile` / `-PublicKey`.
- La clave **privada** vive SOLO en el controlador: `~/.ssh/rmm_ci_ed25519`.
  Nunca se incluye en el repo, en el script ni en el ISO. No lleva passphrase
  (uso desatendido en CI): la máquina controladora es la raíz de confianza.

## Cuenta SSH: Administrador integrado (default) vs cuenta dedicada

- **Administrador integrado** (default): no crea cuentas, no toca el registro
  y está **exento del filtrado UAC remoto** → el token del SSH sale elevado
  sin `LocalAccountTokenFilterPolicy`. Se detecta por **SID** (terminación
  `-500`) y se **renombra a `RMMCICD`** (o lo que valga `-UserName`): interfaz
  `ssh` estable en toda la flota pese al nombre localizado
  (`Administrador`, `Administrator`, …). Se habilita si está deshabilitado.
  Si el nombre objetivo ya existe con otro SID, el rename se salta (avisa) y
  el ssh usa el nombre detectado. **Disruptivo**: resetea su contraseña a la
  aleatoria de un solo uso en cada run (si humanos usan esa cuenta, necesitan
  la contraseña impresa; y los audits atribuyen todo a la cuenta integrada —
  el SID sigue siendo RID 500). Caveat: en un controlador de dominio, RID 500
  = Administrator del dominio (los objetivos DC son scan-only de todas formas).
- **`-CreateUser`** (cuenta dedicada, p.ej. **RMMCICD**): nombre predecible
  para el controlador (`ssh RMMCICD@host` en cualquier idioma), auditable y
  revocable sin tocar la cuenta integrada. El login SSH es un logon de
  **red**: el filtrado de tokens UAC le daría un token **no elevado** por
  defecto, así la ruta fija `LocalAccountTokenFilterPolicy=1` — ese valor
  debilita el filtrado UAC remoto para **todas** las cuentas locales admin de
  la máquina (aceptable en objetivos CI dedicados).

## Uso en el objetivo (PowerShell elevado)

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File .\enable-rmm-ssh.ps1
```

Opcional: `-CreateUser` (cuenta dedicada RMMCICD en vez del Administrador
integrado), `-AutoReboot` (reinicia solo si stagea), `-PublicKeyFile` (otra
clave), `-PwshVersion 7.4.6` (fijar versión de pwsh en vez de "latest"),
`-SetPassword` (override de la contraseña), `-Port`, `-UserName` (nombre
estable de la cuenta SSH — el Administrador integrado se renombra a él).
`-Phase2` es interno (lo usa la tarea stageada). La
contraseña **siempre** se genera aleatoriamente (mostrada **una sola vez**, en
consola o en el log de fase 2; no se guarda): la cuenta solo se usa por SSH, y
el sshd de Windows rechaza cuentas sin contraseña incluso con autenticación
por clave pública. En una re-ejecución la contraseña se regenera (inofensivo:
la autenticación real es la clave).

## Desde el controlador

La interfaz es estable en toda la flota: el usuario es **`RMMCICD`** (el
Administrador integrado renombrado; con `-CreateUser`, la cuenta dedicada).
El summary del script confirma el nombre resuelto:

```sh
ssh -i ~/.ssh/rmm_ci_ed25519 RMMCICD@<host>
```

Opcional: entrada `Host` en `~/.ssh/config` con `IdentityFile ~/.ssh/rmm_ci_ed25519`
y `User RMMCICD` para no repetir flags.

## Notas de seguridad

- La clave **pública** embevida es material público por diseño; lo que da acceso
  es la **privada**, que nunca sale del controlador.
- `PasswordAuthentication no`: solo autenticación por clave pública.
- La descarga de pwsh es por HTTPS desde github.com y se verifica contra
  SHA256 (mismatch = aborta; sin hash disponible = avisa e instala).
- La cuenta se une a `Administrators`: los inicios SSH reciben token elevado,
  necesario para el arnés de humo de CI.
- `administrators_authorized_keys` con ACL estricta; cualquier otra ACL desactiva
  la auth por clave en silencio (el script la configura automáticamente).
- El log de fase 2 (`%ProgramData%\RMM\`) contiene la contraseña de un solo uso:
  ACL restringida + borrar tras verificar.
- El servicio `ssh-agent` (OpenSSH Authentication Agent) **no** es necesario en
  el objetivo: es lado cliente (guarda claves para autenticaciones SALIENTES).
  El sshd verifica las firmas directamente contra `administrators_authorized_keys`.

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
ejecuta `oscdimg -n C:\rmm-iso-stage C:\rmm-ssh-provision.iso`.