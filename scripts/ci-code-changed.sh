#!/usr/bin/env bash
# Decides whether a CI run must build and test the code or only touches documentation.
# Writes code=true|false to $GITHUB_OUTPUT (stdout when run by hand), and rust=true|false:
# whether the change can affect the real-tool Rust tests (job rust-tools of build.yml).
#
# Fail-safe: whatever cannot be proved to be documentation-only runs the full pipeline
# (tags, manual and scheduled runs, new branches, API errors, very large diffs).
# A diff with no file at all (a branch sync merge) has nothing to build.
#
# Inputs (environment): EVENT_NAME, REF_TYPE, REPOSITORY, BASE_SHA, HEAD_SHA, GH_TOKEN.
set -euo pipefail

# Documentation paths: Markdown anywhere, the docs folder and README images. None of
# them is bundled into the app (no .md import, no go:embed of docs).
readonly DOC_PATH_PATTERN='(\.md$|^docs/|^assets/images/)'
# The compare API lists at most 300 files: a diff that reaches the cap is treated as code.
readonly COMPARE_FILE_LIMIT=300
readonly ZERO_SHA='0000000000000000000000000000000000000000'
# What the real-tool Rust tests exercise (their internal packages and modules), plus the CI files
# that define their job.
readonly RUST_PATH_PATTERN='^(internal/(languages/rust|ide|codestudio|jsonutil|procutil|netpolicy)/|go\.(mod|sum)$|\.github/workflows/(build|changes)\.yml$|scripts/ci-code-changed\.sh$)'

# rust defaults to code: a run that cannot compare the diff runs the Rust tests too.
emit() {
  local code="$1" reason="$2" rust="${3:-$1}"
  {
    echo "code=${code}"
    echo "rust=${rust}"
  } >> "${GITHUB_OUTPUT:-/dev/stdout}"
  echo "code=${code} rust=${rust}: ${reason}"
}

if [[ "${REF_TYPE:-}" == "tag" ]]; then
  emit true "tag build"
  exit 0
fi
if [[ "${EVENT_NAME:-}" != "push" && "${EVENT_NAME:-}" != "pull_request" ]]; then
  emit true "event ${EVENT_NAME:-unknown}"
  exit 0
fi
if [[ -z "${BASE_SHA:-}" || "${BASE_SHA}" == "${ZERO_SHA}" || -z "${HEAD_SHA:-}" ]]; then
  emit true "no base commit to compare with"
  exit 0
fi

if ! files="$(gh api "repos/${REPOSITORY}/compare/${BASE_SHA}...${HEAD_SHA}" --jq '.files[].filename')"; then
  emit true "compare API failed"
  exit 0
fi
count="$(grep -c . <<< "${files}" || true)"
if [[ "${count}" -eq 0 ]]; then
  # A merge that only syncs branches (main back into develop) changes no file.
  emit false "no changed files"
  exit 0
fi
if [[ "${count}" -ge "${COMPARE_FILE_LIMIT}" ]]; then
  emit true "${count} changed files"
  exit 0
fi

code_files="$(grep -Ev "${DOC_PATH_PATTERN}" <<< "${files}" || true)"
if [[ -n "${code_files}" ]]; then
  rust=false
  if grep -Eq "${RUST_PATH_PATTERN}" <<< "${code_files}"; then
    rust=true
  fi
  emit true "$(grep -c . <<< "${code_files}") code files, first: $(head -n 1 <<< "${code_files}")" "${rust}"
  exit 0
fi
emit false "${count} documentation files only"
