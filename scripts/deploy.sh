#!/usr/bin/env bash
# Deploy questkit (p) and questboard (r) to a gno.land chain.
#
#   KEY=<gnokey key name> ./scripts/deploy.sh [suffix]
#
# The namespace is the key's own address (gno.land/{p,r}/<g1addr>/...), so no
# name registration is needed. Packages are rewritten into a temp dir so the
# same sources can be deployed under any address or version suffix.
set -euo pipefail
cd "$(dirname "$0")/.."

: "${KEY:?set KEY to a gnokey key name}"
REMOTE="${REMOTE:-https://rpc.onyx.testnets.gno.land:443}"
CHAINID="${CHAINID:-onyx-1}"
HOME_FLAG=${GNOKEY_HOME:+-home "$GNOKEY_HOME"}
SUFFIX="${1:-}"          # e.g. "v2" -> .../questboard/v2 (must be vN)
[[ -z "$SUFFIX" || "$SUFFIX" =~ ^v[0-9]+$ ]] || { echo "suffix must look like v2"; exit 1; }
SRC_ADDR="g12w9l02nsk22ph99vrwnyum82rs0f7snpsksxvf"

ADDR=$(gnokey list $HOME_FLAG | awk -v k="$KEY" '$2==k {for(i=1;i<=NF;i++) if($i=="addr:") print $(i+1)}')
[ -n "$ADDR" ] || { echo "key $KEY not found"; exit 1; }

P="gno.land/p/$ADDR/questkit${SUFFIX:+/$SUFFIX}"
R="gno.land/r/$ADDR/questboard${SUFFIX:+/$SUFFIX}"
TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT
for pkg in p/questkit r/questboard; do
  mkdir -p "$TMP/$pkg"
  cp gno/$pkg/*.gno gno/$pkg/gnomod.toml "$TMP/$pkg/"
  sed -i "s#gno.land/p/$SRC_ADDR/questkit#$P#g; s#gno.land/r/$SRC_ADDR/questboard#$R#g" "$TMP/$pkg/"*
done

pw() { if [ -n "${GNOKEY_PASSWORD_FILE:-}" ]; then cat "$GNOKEY_PASSWORD_FILE"; fi; }

deploy() { # pkgpath dir
  echo "==> addpkg $1"
  pw | gnokey maketx addpkg $HOME_FLAG ${GNOKEY_PASSWORD_FILE:+-insecure-password-stdin} \
    -pkgpath "$1" -pkgdir "$2" \
    -gas-fee 100000ugnot -gas-wanted 90000000 -max-deposit 10000000ugnot \
    -broadcast -chainid "$CHAINID" -remote "$REMOTE" "$KEY"
}
[ -n "${SKIP_P:-}" ] || deploy "$P" "$TMP/p/questkit"
sleep 6
deploy "$R" "$TMP/r/questboard"
echo
echo "Realm:  $R"
echo "Web:    https://onyx.testnets.gno.land/${R#gno.land/}"
