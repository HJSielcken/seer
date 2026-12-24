#!/usr/bin/env bash
# What the Android workflow does (.github/workflows/android.yml): build, release, screenshots or comment.
set -euo pipefail

SHOTS_REF=refs/screenshots/all
FOLDER=${PR:+pr-$PR}
FOLDER=${FOLDER:-main}

# Tests the shared code and builds one APK in out/: a debug build, which is quicker, or with a version a release
# build, made smaller and faster by R8.
build() {
  if [ -n "${RELEASE_KEYSTORE_BASE64:-}" ]; then
    # A PKCS12 keystore with one password and the key under the alias "seer".
    export RELEASE_KEYSTORE_PATH="$RUNNER_TEMP/release.keystore"
    base64 -d <<<"$RELEASE_KEYSTORE_BASE64" >"$RELEASE_KEYSTORE_PATH"
  fi
  if [ -n "${VERSION:-}" ] && ! [[ $VERSION =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
    echo "::error::The version has to look like 0.1.0, not $VERSION"
    exit 1
  fi
  rm -rf out && mkdir out
  if [ -n "${VERSION:-}" ]; then
    ./gradlew test :app:assembleRelease
    cp app/build/outputs/apk/release/app-release.apk "out/seer-$VERSION.apk"
  else
    ./gradlew test :app:assembleDebug
    cp app/build/outputs/apk/debug/app-debug.apk "out/seer-debug-${PR:+pr$PR-}$VERSION_CODE.apk"
  fi
}

# Puts the debug APK of main in the debug-latest prerelease, or in a release of its own when a version is given.
release() {
  local apk
  apk=$(ls out/*.apk)
  if [ -n "${VERSION:-}" ]; then
    # Not "v...": that tag builds the Docker image (docker.yml).
    gh release create "app-v$VERSION" "$apk" --target "$SHA" --title "Android app $VERSION" --latest=false --generate-notes
    return
  fi
  cp "$apk" out/seer-debug.apk
  if gh release view debug-latest >/dev/null 2>&1; then
    gh api -X PATCH "repos/$GITHUB_REPOSITORY/git/refs/tags/debug-latest" -f sha="$SHA" -F force=true >/dev/null
    gh release upload debug-latest out/seer-debug.apk --clobber
  else
    gh release create debug-latest out/seer-debug.apk --target "$SHA" --prerelease --title "Android app, latest debug build" \
      --notes "The app as it is on main. Every change to the app makes a new one. It installs beside a numbered release."
  fi
}

# Draws every screen and keeps the pictures in a hidden ref, one folder per pull request, so a clone never gets them.
# On a pull request only with the label "screenshots", as it takes a while.
screenshots() {
  if [ "$GITHUB_EVENT_NAME" = pull_request ] &&
    ! jq -e '.pull_request.labels | any(.name == "screenshots")' "$GITHUB_EVENT_PATH" >/dev/null; then
    echo "No label \"screenshots\", so none are made."
    return
  fi
  # Maven Central sometimes turns down its download of Android with "too many requests". Only that is tried again.
  local try log="$RUNNER_TEMP/gradle.log"
  for try in 1 2 3; do
    if ./gradlew :app:recordRoborazziDebug -Pscreenshots 2>&1 | tee "$log"; then break; fi
    if [ "$try" = 3 ] || ! grep -q "status code 429" "$log"; then return 1; fi
    sleep $((try * 60))
  done

  local shots="$PWD/app/build/outputs/roborazzi" tree="$RUNNER_TEMP/shots" base now try
  now=$(date +%s)
  git config user.name "github-actions[bot]"
  git config user.email "41898282+github-actions[bot]@users.noreply.github.com"
  for try in 1 2 3 4 5; do
    if git fetch -q --depth=1 origin "+$SHOTS_REF:$SHOTS_REF"; then
      base=$(git rev-parse "$SHOTS_REF")
    else
      base=$(git commit-tree -m Screenshots "$(git mktree </dev/null)")
    fi
    git worktree remove -f "$tree" 2>/dev/null || true
    git worktree add -q --detach "$tree" "$base"
    (
      cd "$tree"
      rm -rf "$FOLDER" && mkdir "$FOLDER"
      cp "$shots"/*.png "$FOLDER/"
      echo "$now" >"$FOLDER/.updated"
      # Folders of pull requests nobody pushed to for a month go.
      for d in pr-*/; do
        [ -d "$d" ] || continue
        [ $((now - $(cat "$d.updated" 2>/dev/null || echo 0))) -gt $((30 * 86400)) ] && rm -rf "$d"
      done
      git add -A .
      git commit -q --allow-empty -m "Screenshots of $FOLDER at ${SHA::7}"
    )
    # Another run may have pushed in between: then start again from its pictures.
    git -C "$tree" push -q origin "HEAD:$SHOTS_REF" && break
    [ "$try" = 5 ] && exit 1
    sleep $((try * 3))
  done
  echo "commit=$(git -C "$tree" rev-parse HEAD)" >>"$GITHUB_OUTPUT"
}

# Keeps one comment on the pull request with the APK and the screenshots.
comment() {
  local mark="<!-- seer-android -->" run="$GITHUB_SERVER_URL/$GITHUB_REPOSITORY/actions/runs/$GITHUB_RUN_ID"
  local body="$RUNNER_TEMP/comment.md" id file
  {
    echo "$mark"
    if [ "$BUILD" = success ]; then
      echo "**[Download the Android app]($APK)** (${SHA::7}, kept for 7 days)"
    else
      echo "**The Android app didn't build** at ${SHA::7}. [See what went wrong]($run)"
    fi
    echo
    if [ "$SCREENSHOTS" != success ]; then
      echo "The screenshots failed. [See what went wrong]($run)"
    elif [ -z "$COMMIT" ]; then
      echo "For screenshots, add the label \`screenshots\` and push."
    else
      git fetch -q --depth=1 origin "$COMMIT"
      echo "<details><summary>Screenshots</summary>"
      echo
      git ls-tree --name-only "$COMMIT:$FOLDER" | grep '\.png$' | while read -r file; do
        echo "<img src=\"$GITHUB_SERVER_URL/$GITHUB_REPOSITORY/blob/$COMMIT/$FOLDER/$file?raw=true\" width=\"240\" alt=\"${file%.png}\" title=\"${file%.png}\">"
      done
      echo
      echo "</details>"
    fi
  } >"$body"
  id=$(gh api "repos/$GITHUB_REPOSITORY/issues/$PR/comments?per_page=100" \
    --jq "[.[] | select(.user.login == \"github-actions[bot]\" and (.body | startswith(\"$mark\")))][0].id // empty")
  if [ -n "$id" ]; then
    gh api -X PATCH "repos/$GITHUB_REPOSITORY/issues/comments/$id" -F body=@"$body" >/dev/null
  else
    gh api "repos/$GITHUB_REPOSITORY/issues/$PR/comments" -F body=@"$body" >/dev/null
  fi
}

case "${1:-}" in
  build | release | screenshots | comment) "$1" ;;
  *) echo "Usage: $0 build|release|screenshots|comment" >&2; exit 2 ;;
esac
