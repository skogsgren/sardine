#!/usr/bin/bash
set -euo pipefail

here=$(cd -- "$(dirname -- "$0")" && pwd -P)
cfg=$HOME/.config/sardine
units=$HOME/.config/systemd/user
mkdir -p "$HOME/.local/bin" "$cfg" "$units"

ln -sfn "$here/sardine" "$HOME/.local/bin/sardine"
ln -sfn "$here/gateway.Caddyfile" "$cfg/Caddyfile"
ln -sfn "$here/sardine-gateway.service" "$units/sardine-gateway.service"

if [ -e "$cfg/gateway.env" ]; then
    chmod 0600 "$cfg/gateway.env"
    echo "install: kept $cfg/gateway.env"
else
    install -m 0600 /dev/null "$cfg/gateway.env"
    printf '%s\n' \
        'GATEWAY_URL=http://127.0.0.1:4000' \
        'GATEWAY_KEY=' \
        'OPENAI_API_KEY=' \
        'OPENROUTER_API_KEY=' \
        'SARDINE_PROVIDERS="litellm openrouter openai"' >"$cfg/gateway.env"
    echo "install: created $cfg/gateway.env"
    echo "         fill in the keys, then run"
    echo "systemctl --user restart sardine-gateway"
fi

if [ -x "$HOME/.local/bin/uv" ]; then
    "$HOME/.local/bin/sardine" bash -c 'uv tool install poetry && uv tool install ruff' ||
        echo "install: warning: could not install poetry/ruff" >&2
fi

if systemctl --user show-environment >/dev/null 2>&1; then
    systemctl --user daemon-reload
    if systemctl --user enable --now sardine-gateway.service; then
        echo "install: sardine-gateway is running"
    else
        echo "install: warning: sardine-gateway did not start" >&2
        systemctl --user status --no-pager sardine-gateway.service >&2 || true
    fi
else
    echo "install: warning: no systemd user session; enable by hand" >&2
fi
