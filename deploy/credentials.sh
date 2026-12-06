#!/bin/sh
# Local, already-rooted router. Never print passwords or pass them in argv.
set -eu
umask 077
export PATH=/usr/sbin:/usr/bin:/sbin:/bin LC_ALL=C
fail() { echo "ERROR: $*" >&2; exit 1; }
[ "$(id -u)" = 0 ] && [ "$#" = 2 ] || fail "Usage: credentials.sh HOUSE root|agent"
case "$1" in 1) GW=192.168.8.1;; 2) GW=192.168.254.1;; *) fail "Invalid house";; esac
MODE=$2
ip -4 addr show dev br-lan | grep -Fq "inet $GW/24 " || fail "Wrong router"
grep -q ' /data ext4 ' /proc/mounts || fail "Persistent data unavailable"
SRC=$(CDPATH= cd -- "$(dirname "$0")" && pwd)
(cd "$SRC" && sha256sum -c SHA256SUMS >/dev/null) || fail "Bundle checksum"
D=/data/g5tc-credentials
RC=/etc/rc.local
AG=/data/zte-agent
KEY=$D/agent.password
[ ! -L "$D" ] && [ ! -L "$KEY" ] && [ ! -L "$RC" ] || fail "Unexpected symlink"
if [ -e "$D" ]; then
    [ -d "$D" ] && [ "$(stat -c '%u:%a' "$D")" = 0:700 ] || fail "Credentials directory not private"
else
    mkdir "$D"; chown root:root "$D"; chmod 700 "$D"
fi
mkdir "$D/.lock" 2>/dev/null || fail "Credential operation locked"
TTY=
WORK=
cleanup() {
    [ -z "$TTY" ] || stty "$TTY" 2>/dev/null || :
    if [ -n "$WORK" ]; then
        if [ -f "$WORK/retain" ]; then echo "Private rollback material retained at $WORK; do not share it" >&2; else rm -rf "$WORK"; fi
    fi
    rmdir "$D/.lock" 2>/dev/null || :
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM
[ -t 0 ] || fail "Trusted interactive local SSH required"
case "$MODE" in
root)
    if [ -f "$D/root-verified" ]; then
        echo "Root password already changed; Windows will verify a new password-only session."
        exit 0
    fi
    command -v passwd >/dev/null || fail "passwd unavailable"
    printf 'Change the root account password now? [y/N]: '
    IFS= read -r OK; [ "$OK" = y ] || fail "Root password change not authorized"
    echo "Choose a unique strong password and retain it securely."
    echo "Keep this SSH session open until a second password login succeeds."
    while :; do
        passwd root || fail "passwd failed"
        echo "Open a SECOND PowerShell window; do not close this session."
        echo "Run the following command and enter the NEW root password:"
        printf 'ssh -o PubkeyAuthentication=no -o PreferredAuthentications=password,keyboard-interactive -o ControlMaster=no -o ControlPath=none -p %s root@%s "id -u"\n' "$(printf '%s' "${SSH_CONNECTION:-}" | awk '{print $4}')" "$GW"
        printf 'Did the second connection return 0? [y=continue/r=reset/N=abort]: '
        IFS= read -r OK
        case "$OK" in y) break;; r) continue;; *) fail "Password not confirmed; keep local recovery access";; esac
    done
    # This is not a verification claim. The Windows wrapper independently
    # forces a fresh password-only session before writing root-verified.
    touch "$D/root-changed"
    echo "Root password changed; awaiting independent Windows verification."
    ;;
agent)
    [ -f "$D/root-verified" ] || fail "Root SSH must be independently verified first"
    [ -x "$AG" ] && [ -f "$RC" ] || fail "Expected agent or startup script missing"
    for x in pidof netstat readlink awk tr nohup; do command -v "$x" >/dev/null || fail "Missing $x"; done
    agent_pid() {
        pids=$(pidof zte-agent 2>/dev/null || :)
        set -- $pids
        [ "$#" = 1 ] || return 1
        [ "$(readlink "/proc/$1/exe" 2>/dev/null)" = "$AG" ] || return 1
        printf '%s\n' "$1"
    }
    listening() { netstat -lnt 2>/dev/null | awk '$4~/[:.]9090$/&&/LISTEN/{ok=1} END{exit !ok}'; }
    env_matches() {
        p=$(agent_pid) || return 1
        tr '\000' '\n' < "/proc/$p/environ" |
            awk 'NR==FNR{secret=$0;next} $0=="ZTE_AGENT_PASSWORD=" secret{ok=1} END{exit !ok}' "$1" -
    }
    LINE='export ZTE_AGENT_PASSWORD="$(cat /data/g5tc-credentials/agent.password)"'
    if [ -f "$D/agent-changed" ]; then
        [ "$(stat -c '%u:%a' "$KEY")" = 0:600 ] && grep -Fxq "$LINE" "$RC" && env_matches "$KEY" && listening ||
            fail "Previous agent password rotation requires local review"
        echo "Agent password startup and running environment verified; dashboard login still needs a functional check."
        exit 0
    fi
    [ ! -e "$KEY" ] || fail "Unfinished agent password rotation; inspect locally"
    # Accept only the observed jailbreak startup format, never arbitrary shell code.
    [ "$(grep -c 'ZTE_AGENT_PASSWORD' "$RC" || :)" = 1 ] || fail "Unrecognized agent password startup configuration"
    grep -Eq "^export ZTE_AGENT_PASSWORD='[^']+';[[:space:]]*$" "$RC" || fail "Unsupported startup password format"
    grep -Fq 'nohup /data/zte-agent ' "$RC" || fail "Unrecognized agent launch command"
    OLD_PID=$(agent_pid) || fail "Expected exactly one running agent"
    listening || fail "Agent port 9090 not listening"
    WORK=$(mktemp -d "$D/.rotate.XXXXXX")
    chmod 700 "$WORK"
    cp -p "$RC" "$WORK/rc.before"; chmod 600 "$WORK/rc.before"
    tr '\000' '\n' < "/proc/$OLD_PID/environ" |
        awk '/^ZTE_AGENT_PASSWORD=/{sub(/^ZTE_AGENT_PASSWORD=/,""); print; n++} END{if(n!=1)exit 1}' > "$WORK/old.password" ||
        fail "Cannot capture running agent credential for rollback"
    [ -s "$WORK/old.password" ] || fail "Empty running agent credential"
    TTY=$(stty -g)
    printf 'New ZTE agent password (16-64 characters; letters, digits, ._~!@%%+=-): '
    stty -echo; IFS= read -r A; stty "$TTY"; printf '\n'
    printf '%s\n' "$A" | grep -Eq '^[A-Za-z0-9._~!@%+=-]{16,64}$' || fail "Invalid password"
    printf 'Repeat new agent password: '
    stty -echo; IFS= read -r B; stty "$TTY"; printf '\n'
    [ "$A" = "$B" ] || fail "Passwords differ"
    printf '%s\n' "$A" > "$WORK/new.password"
    unset A B
    if cmp -s "$WORK/new.password" "$WORK/old.password"; then fail "Choose a different password"; fi
    # Only replace the one recognized export; no other startup edits.
    awk -v line="$LINE" '/^export ZTE_AGENT_PASSWORD=/{print line;next}{print}' "$RC" > "$WORK/rc.new"
    sh -n "$WORK/rc.new" || fail "Startup script syntax"
    install_rc() {
        tmp=$(mktemp /etc/.g5tc-credentials.XXXXXX)
        if ! cp "$1" "$tmp" || ! chown root:root "$tmp" || ! chmod 700 "$tmp" || ! mv -f "$tmp" "$RC"; then
            rm -f "$tmp"; return 1
        fi
    }
    stop_agent() {
        p=$(agent_pid) || return 1
        kill "$p" || return 1
        i=0
        while kill -0 "$p" 2>/dev/null; do
            i=$((i+1)); [ "$i" -lt 15 ] || return 1; sleep 1
        done
        ! pidof zte-agent >/dev/null 2>&1
    }
    start_agent() {
        (
            ZTE_AGENT_PASSWORD=$(cat "$1")
            export ZTE_AGENT_PASSWORD
            nohup "$AG" >>/tmp/zte-agent.log 2>&1 </dev/null &
        )
    }
    wait_agent() {
        i=0
        while [ "$i" -lt 20 ]; do
            if env_matches "$1" && listening; then return 0; fi
            i=$((i+1)); sleep 1
        done
        return 1
    }
    # Keep the old credential only inside a private temporary directory until
    # the new process and startup config are verified. No plaintext in logs.
    touch "$WORK/retain"
    cp "$WORK/new.password" "$KEY.new"
    chown root:root "$KEY.new"; chmod 600 "$KEY.new"; mv "$KEY.new" "$KEY"
    if install_rc "$WORK/rc.new" && stop_agent && start_agent "$KEY" && wait_agent "$KEY"; then
        touch "$D/agent-changed"
        rm -f "$WORK/retain"
        echo "Agent restarted, new environment and TCP 9090 verified."
        echo "Test authenticated dashboard access with the new password; process checks do not prove API authentication."
    else
        echo "Agent rotation failed; attempting local rollback" >&2
        if agent_pid >/dev/null 2>&1; then stop_agent || fail "Cannot stop agent for rollback"; fi
        install_rc "$WORK/rc.before" || fail "Cannot restore startup script"
        rm -f "$KEY"
        start_agent "$WORK/old.password" && wait_agent "$WORK/old.password" || fail "Agent rollback not verified"
        rm -f "$WORK/retain"
        fail "Old agent configuration restored; deployment stopped"
    fi
    ;;
*) fail "Unknown credential phase";;
esac
