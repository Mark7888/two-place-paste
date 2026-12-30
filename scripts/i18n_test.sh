#!/usr/bin/env bash
# Tests for scripts/i18n/check.mjs, each against a throwaway catalog folder.
#
#   scripts/i18n_test.sh
#
# Needs node. Exits non-zero, naming the failing case, if any expectation does
# not hold.

set -euo pipefail

script="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/i18n/check.mjs"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

# The runner's own variables would send these reports to its job summary.
unset GITHUB_ACTIONS GITHUB_STEP_SUMMARY

failures=0
fail() {
	echo "FAIL $1" >&2
	failures=$((failures + 1))
}

# catalog CASE TAG JSON: write one language of a case.
catalog() {
	mkdir -p "$work/$1"
	printf '%s\n' "$3" >"$work/$1/$2.json"
}

# english CASE: the source most cases share.
english() {
	catalog "$1" en '{
	  "_meta": { "name": "English" },
	  "sync": { "upload": "Upload {{name}}", "size": "{{size, bytes}} left" },
	  "files_one": "One file",
	  "files_other": "{{count}} files"
	}'
}

# run CASE WANT-STATUS [ARG…]: check the case; its output goes to CASE.out.
run() {
	local name=$1 want=$2 got=0
	shift 2
	node "$script" "$@" "app=$work/$name" >"$work/$name.out" 2>&1 || got=$?
	if [[ $got != "$want" ]]; then
		fail "$name: exit status $got, want $want"
		cat "$work/$name.out" >&2
	fi
}

# prints CASE TEXT: the case's output must contain the line TEXT.
prints() {
	grep -qxF -- "$2" "$work/$1.out" || fail "$1: no line '$2' in: $(cat "$work/$1.out")"
}

# --- a complete translation, with words in another order ----------------------
english complete
catalog complete hu '{
  "_meta": { "name": "Magyar" },
  "sync": { "upload": "{{ name }} feltöltése", "size": "Maradt: {{size,bytes}}" },
  "files_one": "Egy fájl", "files_other": "{{count}} fájl"
}'
run complete 0
prints complete "app hu: 4/4 (100%)"

# --- each kind of gap ---------------------------------------------------------
english gaps
catalog gaps hu '{
  "_meta": { "name": "Magyar" },
  "sync": { "upload": "Feltöltés", "size": "", "old": "Régi" },
  "files_other": "{{db}} fájl"
}'
run gaps 1
prints gaps "app hu: 0/4 (0%)"
prints gaps "  missing: sync.size"
prints gaps "  missing: files_one"
prints gaps "  placeholders: sync.upload lacks {{name}}"
prints gaps "  placeholders: files_other has unknown {{db}}"
prints gaps "  not in English: sync.old"

# --- a dropped format would show a raw number ---------------------------------
english format
catalog format hu '{
  "_meta": { "name": "Magyar" },
  "sync": { "upload": "{{name}} feltöltése", "size": "Maradt: {{size}}" },
  "files_one": "Egy fájl", "files_other": "{{count}} fájl"
}'
run format 1
prints format "  placeholders: sync.size lacks {{size, bytes}} and has unknown {{size}}"

# --- plural forms follow the language, not English ----------------------------
english plurals
catalog plurals pl '{
  "_meta": { "name": "Polski" },
  "sync": { "upload": "Wyślij {{name}}", "size": "Zostało {{size, bytes}}" },
  "files_one": "Jeden plik", "files_few": "{{count}} pliki", "files_other": "{{count}} pliku"
}'
catalog plurals ja '{
  "_meta": { "name": "日本語" },
  "sync": { "upload": "{{name}}を送信", "size": "残り{{size, bytes}}" },
  "files_other": "{{count}}個のファイル"
}'
run plurals 1
prints plurals "  missing: files_many"
prints plurals "app ja: 3/3 (100%)"

# --- text left in English is listed, and is not a failure ---------------------
english same
catalog same hu '{
  "_meta": { "name": "Magyar" },
  "sync": { "upload": "Upload {{name}}", "size": "Maradt: {{size, bytes}}" },
  "files_one": "Egy fájl", "files_other": "{{count}} fájl"
}'
run same 0
prints same "  same as English: sync.upload"

# --- files that cannot be used ------------------------------------------------
english unnamed
catalog unnamed hu '{ "sync": { "upload": "{{name}}", "size": "{{size, bytes}}" }, "files_one": "a", "files_other": "{{count}}" }'
run unnamed 1
prints unnamed "  invalid: _meta.name is missing; the language picker shows it"

english broken
catalog broken hu '{ "sync": '
run broken 1

english tag
catalog tag hungarian_1 '{ "_meta": { "name": "Magyar" } }'
run tag 1

catalog nosource hu '{ "_meta": { "name": "Magyar" } }'
run nosource 1

# --- nothing to compare -------------------------------------------------------
english alone
run alone 0
run absent 0

# --- --warn-only reports the same and passes ----------------------------------
english warn
catalog warn hu '{ "_meta": { "name": "Magyar", "englishName": "Hungarian" }, "sync": { "upload": "{{name}} feltöltése" } }'
run warn 0 --warn-only --notes "$work/notes.md"
prints warn "  missing: sync.size"
grep -qxF -- "- Hungarian: app 25%" "$work/notes.md" || fail "notes: $(cat "$work/notes.md")"

run complete 0 --warn-only --notes "$work/none.md"
[[ -f "$work/none.md" && ! -s "$work/none.md" ]] || fail "notes: a complete language is mentioned"

# --- in GitHub Actions --------------------------------------------------------
export GITHUB_ACTIONS=true GITHUB_STEP_SUMMARY="$work/summary.md"
run warn 0 --warn-only
grep -q '^::warning file=.*warn/hu.json::app hu%0Amissing: sync.size%0A' "$work/warn.out" || fail "annotation: $(cat "$work/warn.out")"
# shellcheck disable=SC2016 # the backticks are Markdown
grep -qxF -- '| Magyar (`hu`) | app | 1/4 (25%) | 3 |' "$work/summary.md" || fail "summary: $(cat "$work/summary.md")"
run gaps 1
grep -q '^::error file=' "$work/gaps.out" || fail "a strict run did not annotate an error"

# --- wrong usage is not mistaken for a gap ------------------------------------
status=0
node "$script" --nonsense >/dev/null 2>&1 || status=$?
[[ $status == 2 ]] || fail "unknown flag: exit status $status, want 2"

if [[ $failures -gt 0 ]]; then
	echo "$failures failure(s)" >&2
	exit 1
fi
echo "i18n: all tests passed"
