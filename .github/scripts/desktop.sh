#!/usr/bin/env bash
# The steps of .github/workflows/desktop.yml, in the order it runs them.
set -euo pipefail
cd "$(dirname "$0")/../.."

case "$1" in
  # reuse gets the package of the last release, when what it is made of is still the same.
  reuse)
    last=$(gh api "repos/$GITHUB_REPOSITORY/releases/latest" --jq .tag_name)
    git fetch --quiet --depth=1 origin tag "$last"
    if git diff --quiet "$last" HEAD -- desktop .github/scripts/desktop.sh &&
      gh release download "$last" --repo "$GITHUB_REPOSITORY" --pattern 'seer-desktop_*.deb' --dir out; then
      echo "The package of $last is still the same."
      echo "same=true" >>"$GITHUB_OUTPUT"
    fi
    ;;
  libraries)
    sudo apt-get update -q
    sudo apt-get install -qy --no-install-recommends libwebkit2gtk-4.1-dev libmpv-dev
    ;;
  # test compiles with the settings of the package, so build has little left to do.
  test)
    cd desktop
    cargo test --release --locked
    ;;
  build)
    cd desktop
    # Tauri's tool from npm is ready to run; cargo would compile it for minutes.
    npx --yes @tauri-apps/cli@2.13.1 build --ci --bundles deb --config "{\"version\":\"$VERSION\"}" -- --locked
    mkdir -p ../out
    cp target/release/bundle/deb/*.deb ../out/
    ;;
  *)
    echo "desktop.sh doesn't know $1" >&2
    exit 1
    ;;
esac
