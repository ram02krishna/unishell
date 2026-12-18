# Testing `remote user@host` Against a Local Docker `sshd`

UniShell's `remote` mode connects over SSH using `golang.org/x/crypto/ssh` and strictly verifies host keys against `~/.ssh/known_hosts` (or `$UNISHELL_KNOWN_HOSTS`). It never disables host-key verification.

## 1. Start a Disposable Local `sshd` Container

Create an ephemeral SSH keypair outside the repository (do **not** commit private keys or `known_hosts` entries):

```bash
ssh-keygen -t ed25519 -N "" -f /tmp/unishell_test_key
```

Run an OpenSSH container listening on `127.0.0.1:2222`:

```bash
docker run -d --rm --name unishell-sshd \
  -p 127.0.0.1:2222:2222 \
  -e PUID=1000 -e PGID=1000 \
  -e USER_NAME=tester \
  -e PUBLIC_KEY="$(cat /tmp/unishell_test_key.pub)" \
  lscr.io/linuxserver/openssh-server:latest
```

## 2. Register the Container Host Key in a Temporary `known_hosts` File

```bash
ssh-keyscan -p 2222 127.0.0.1 > /tmp/unishell_known_hosts
```

Verify strict host-key rejection first (using an empty `known_hosts` file):

```bash
touch /tmp/empty_known_hosts
UNISHELL_KNOWN_HOSTS=/tmp/empty_known_hosts go run ./cmd/unishell
# Inside UniShell:
# remote -p 2222 -i /tmp/unishell_test_key tester@127.0.0.1
# -> Fails with: host key verification failed ... not in known_hosts
```

## 3. Connect and Test Cross-Dialect Translation

```bash
UNISHELL_KNOWN_HOSTS=/tmp/unishell_known_hosts go run ./cmd/unishell
```

Inside UniShell:

```text
remote -p 2222 -i /tmp/unishell_test_key tester@127.0.0.1
dir /a
Get-ChildItem -Force
exit
```

UniShell detects the remote container OS (`linux`), translates `dir /a` and `Get-ChildItem -Force` into `ls -a`, and executes them on the `sshd` container.

## 4. Clean Up

```bash
docker stop unishell-sshd
rm -f /tmp/unishell_test_key /tmp/unishell_test_key.pub /tmp/unishell_known_hosts /tmp/empty_known_hosts
```
