#!/bin/sh
# One-shot setup for the dev stack: finishes the Jellyfin wizard, creates the
# Movies/Shows libraries and an API key, and hands that key to seer.
set -eu
apk add --no-cache curl jq >/dev/null

JF=http://jellyfin:8096
SEER=http://seer:8484
AUTH='MediaBrowser Client="seer-dev-setup", Device="setup", DeviceId="seer-dev-setup", Version="1.0"'

echo "waiting for jellyfin..."
until curl -sf "$JF/System/Info/Public" >/dev/null; do sleep 2; done

# Jellyfin answers /System/Info/Public before the wizard endpoints are
# ready, so every wizard call is retried.
retry() {
  n=0
  until "$@"; do
    n=$((n + 1)); [ "$n" -ge 60 ] && { echo "gave up: $*" >&2; return 1; }
    sleep 2
  done
}
post() { curl -sf -X POST "$JF$1" -H 'Content-Type: application/json' ${2:+-d "$2"} >/dev/null; }

if [ "$(curl -s "$JF/System/Info/Public" | jq -r .StartupWizardCompleted)" != "true" ]; then
  echo "running jellyfin startup wizard"
  retry curl -sf "$JF/Startup/User" -o /dev/null
  retry post /Startup/Configuration '{"UICulture":"en-US","MetadataCountryCode":"NL","PreferredMetadataLanguage":"en"}'
  retry post /Startup/User '{"Name":"admin","Password":"admin"}'
  retry post /Startup/RemoteAccess '{"EnableRemoteAccess":true,"EnableAutomaticPortMapping":false}'
  retry post /Startup/Complete
fi

login() {
  curl -sf -X POST "$JF/Users/AuthenticateByName" -H "Authorization: $AUTH" -H 'Content-Type: application/json' \
    -d '{"Username":"admin","Pw":"admin"}' >/dev/null
}
retry login
TOKEN=$(curl -sf -X POST "$JF/Users/AuthenticateByName" -H "Authorization: $AUTH" -H 'Content-Type: application/json' \
  -d '{"Username":"admin","Pw":"admin"}' | jq -r .AccessToken)
H="Authorization: $AUTH, Token=\"$TOKEN\""

existing=$(curl -sf "$JF/Library/VirtualFolders" -H "$H" | jq -r '.[].Name')
add_lib() { # name type path
  echo "$existing" | grep -qx "$1" && return 0
  echo "creating jellyfin library $1"
  curl -sf -X POST "$JF/Library/VirtualFolders?name=$1&collectionType=$2&paths=$3&refreshLibrary=true" \
    -H "$H" -H 'Content-Type: application/json' -d '{"LibraryOptions":{}}'
}
add_lib Movies movies %2Fdata%2FMovies
add_lib Shows tvshows %2Fdata%2FSeries

KEY=$(curl -sf "$JF/Auth/Keys" -H "$H" | jq -r '.Items[] | select(.AppName=="seer") | .AccessToken' | head -n1)
if [ -z "$KEY" ]; then
  curl -sf -X POST "$JF/Auth/Keys?app=seer" -H "$H"
  KEY=$(curl -sf "$JF/Auth/Keys" -H "$H" | jq -r '.Items[] | select(.AppName=="seer") | .AccessToken' | head -n1)
fi

echo "waiting for seer..."
until curl -sf "$SEER/api/health" >/dev/null; do sleep 2; done
SA="-u admin:${SEER_AUTH_PASSWORD:-}"
[ -z "${SEER_AUTH_PASSWORD:-}" ] && SA=""
# shellcheck disable=SC2086
curl -sf $SA "$SEER/api/settings" | jq --arg key "$KEY" '.jellyfin.url="http://jellyfin:8096" | .jellyfin.apiKey=$key
  | if (.jellyfin.publicUrl // "") == "" then .jellyfin.publicUrl="http://localhost:8096" else . end' \
  | curl -sf $SA -X PUT "$SEER/api/settings" -H 'Content-Type: application/json' -d @- >/dev/null
# shellcheck disable=SC2086
curl -sf $SA -X POST "$SEER/api/jellyfin/sync" >/dev/null || true

echo
echo "dev stack ready:"
echo "  seer         http://localhost:8484"
echo "  qBittorrent  http://localhost:8888   (admin / adminadmin; no login needed from the LAN)"
echo "  Jellyfin     http://localhost:8096   (admin / admin)"
