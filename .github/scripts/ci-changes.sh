#!/usr/bin/env bash
# Classify a diff into the CI suites that need to run.
#
# Writes go, frontend, and e2e ("true" or "false") to GITHUB_OUTPUT.
# FORCE_ALL=true skips the diff and runs every suite (schedules, manual runs).
# An unclassified path runs every suite, so a new top-level file is covered
# until someone files it below. Docs and deploy-only paths run none.
#
# DIFF_FILE_LIST, when set, is a newline-separated file list used instead of
# git. The workflow does not set it; shell checks do.
set -euo pipefail

if [[ -z "${GITHUB_OUTPUT:-}" ]]; then
  echo "GITHUB_OUTPUT is required" >&2
  exit 1
fi

write_outputs() {
  local go="$1"
  local frontend="$2"
  local e2e="$3"
  {
    echo "go=${go}"
    echo "frontend=${frontend}"
    echo "e2e=${e2e}"
  } >>"${GITHUB_OUTPUT}"
  echo "ci-changes: go=${go} frontend=${frontend} e2e=${e2e}"
}

if [[ "${FORCE_ALL:-}" == "true" ]]; then
  echo "ci-changes: running every suite"
  write_outputs true true true
  exit 0
fi

files=()
if [[ -n "${DIFF_FILE_LIST:-}" ]]; then
  while IFS= read -r line || [[ -n "$line" ]]; do
    [[ -z "$line" ]] && continue
    files+=("$line")
  done <"${DIFF_FILE_LIST}"
else
  base="${DIFF_RANGE_BASE:-}"
  head="${DIFF_RANGE_HEAD:-HEAD}"
  if [[ -z "$base" || "$base" == "0000000000000000000000000000000000000000" ]]; then
    echo "ci-changes: no base commit; running every suite"
    write_outputs true true true
    exit 0
  fi
  if ! git cat-file -e "${base}^{commit}" 2>/dev/null; then
    echo "ci-changes: fetching ${base}"
    if ! git fetch --no-tags --depth=1 origin "$base"; then
      echo "ci-changes: could not fetch ${base}; running every suite"
      write_outputs true true true
      exit 0
    fi
  fi
  if ! git cat-file -e "${head}^{commit}" 2>/dev/null; then
    echo "ci-changes: head ${head} is not available; running every suite"
    write_outputs true true true
    exit 0
  fi
  # --no-renames lists both sides of a move. Without it, moving api/foo.go to
  # docs/telemetry.md shows only the docs path and the Go suite would not run.
  if ! diff_out="$(git diff --no-renames --name-only "$base" "$head")"; then
    echo "ci-changes: git diff failed; running every suite"
    write_outputs true true true
    exit 0
  fi
  while IFS= read -r line || [[ -n "$line" ]]; do
    [[ -z "$line" ]] && continue
    files+=("$line")
  done <<<"${diff_out}"
fi

if [[ ${#files[@]} -eq 0 ]]; then
  echo "ci-changes: no changed files"
  write_outputs false false false
  exit 0
fi

go=false
frontend=false
e2e=false
unknown=false

for f in "${files[@]}"; do
  case "$f" in
    api/* | sql/*)
      go=true
      e2e=true
      ;;
    frontend/*)
      frontend=true
      e2e=true
      ;;
    compose.yml | compose.yaml | docker-compose.yml | docker-compose.yaml | docker-compose.*.yml | docker-compose.*.yaml)
      e2e=true
      ;;
    .github/workflows/lint-and-test.yml)
      go=true
      frontend=true
      ;;
    .github/workflows/e2e.yml)
      e2e=true
      ;;
    .mise.toml | .github/scripts/* | .github/actions/*)
      go=true
      frontend=true
      e2e=true
      ;;
    *.md | LICENSE | LICENSE.* | Dockerfile | .dockerignore | sbxenv.yaml | codecov.yml | k8s/* | .github/ISSUE_TEMPLATE/* | .github/PULL_REQUEST_TEMPLATE/* | .github/CODEOWNERS | .github/dependabot.yml | .github/chainguard/* | .github/workflows/build.yml | .github/workflows/codeql.yml | .github/workflows/deploy_preview.yml)
      ;;
    *)
      echo "ci-changes: unclassified path ${f}"
      unknown=true
      ;;
  esac
done

if [[ "$unknown" == "true" ]]; then
  echo "ci-changes: unclassified path; running every suite"
  write_outputs true true true
  exit 0
fi

printf 'ci-changes: %s files\n' "${#files[@]}"
write_outputs "$go" "$frontend" "$e2e"
