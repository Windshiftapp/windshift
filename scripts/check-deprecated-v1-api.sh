#!/usr/bin/env bash
# Removed v1 API guard.
#
# The v1 REST API (/rest/api/v1) has been removed. New integrations, clients,
# and tooling must use v2 (/rest/api/v2 for bearer tokens, /api/v2 for session
# clients; contract api/openapi-v2.json). This guard fails when first-party
# source names the retired v1 base path:
#
#   scripts/check-deprecated-v1-api.sh, scripts/pre-commit   this guard
#
# It scans files in the git index, so it sees staged new files but ignores
# untracked scratch files. Comment lines are ignored, so documentation and
# rationale comments may name the path freely.
#
# Bypass: set V1_API_SKIP=1 (e.g. for emergency commits).

set -euo pipefail

if [[ "${V1_API_SKIP:-0}" == "1" ]]; then
    echo "  Removed v1 API guard skipped via V1_API_SKIP=1"
    exit 0
fi

REPO_ROOT="$(git rev-parse --show-toplevel)"
cd "$REPO_ROOT"

# Match the v1 base path but not a hypothetical v10.
PATTERN='rest/api/v1([^0-9]|$)'
# Drop comment lines: //, #, * and /* (Go block comments).
NOT_COMMENT=':[0-9]+:[[:space:]]*(//|#|\*|/\*)'

EXCLUDES=(
    'scripts/check-deprecated-v1-api.sh'
    'scripts/pre-commit'
)

files=()
while IFS= read -r path; do
    case "$path" in
        internal/*|cmd/*|windshift-runner/*|frontend/src/*|packages/*|scripts/*) ;;
        *) continue ;;
    esac
    skip=0
    for exclude in "${EXCLUDES[@]}"; do
        if [[ "$path" == "$exclude"* ]]; then
            skip=1
            break
        fi
    done
    [[ "$skip" -eq 1 ]] && continue
    case "$path" in
        *.go|*.ts|*.tsx|*.js|*.jsx|*.mjs|*.svelte) files+=("$path") ;;
    esac
done < <(git ls-files)

violations=()
if [[ "${#files[@]}" -gt 0 ]]; then
    while IFS= read -r match; do
        [[ -z "$match" ]] && continue
        violations+=("$match")
    done < <(grep -HnE "$PATTERN" "${files[@]}" 2>/dev/null | grep -vE "$NOT_COMMENT" || true)
fi

if [[ "${#violations[@]}" -gt 0 ]]; then
    echo "FAIL: the removed v1 API (/rest/api/v1) is referenced in source:"
    printf '  %s\n' "${violations[@]}"
    echo
    echo "Use v2 instead: bearer clients call /rest/api/v2, session clients /api/v2"
    echo "(contract: api/openapi-v2.json); see the API version policy in AGENTS.md."
    echo
    echo "If a line legitimately names v1 (documentation, a guard, or an error"
    echo "message), make it a comment line or extend the allowlist in"
    echo "scripts/check-deprecated-v1-api.sh."
    exit 1
fi

echo "  Removed v1 API guard passed."
