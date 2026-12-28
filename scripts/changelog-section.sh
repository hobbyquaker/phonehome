#!/bin/sh
# Prints the section of one version from the changelog, without its heading: the text of a release.
# Relative links do not work in the notes of a release, so they become links to the file as of that version.
#
#   scripts/changelog-section.sh 1.1.0 [CHANGELOG.md]
#
# The version may carry a leading "v". Fails when the changelog has no section "## <version>" or
# the section is empty, so that a release without notes does not go out.
set -eu
version=${1:?usage: changelog-section.sh <version> [file]}
version=${version#v}
file=${2:-CHANGELOG.md}
section=$(awk -v v="$version" '
	/^## / {
		if (found) exit
		if ($2 == v) { found = 1; next }
	}
	found { print }
' "$file" | sed -e :a -e '/./,$!d' -e '/^\n*$/{$d;N;ba' -e '}')
if [ -z "$section" ]; then
	echo "changelog-section: no section for $version in $file" >&2
	exit 1
fi
base="https://github.com/${GITHUB_REPOSITORY:-hobbyquaker/phonehome}/blob/v$version/"
# Every target without a scheme that does not start with # or / belongs to the repository.
printf '%s\n' "$section" | awk -v base="$base" '{
	out = ""
	while (match($0, /\]\([^)]*\)/)) {
		target = substr($0, RSTART + 2, RLENGTH - 3)
		if (target !~ /^([a-zA-Z][a-zA-Z0-9+.-]*:|#|\/)/) { sub(/^(\.\/)+/, "", target); target = base target }
		out = out substr($0, 1, RSTART + 1) target ")"
		$0 = substr($0, RSTART + RLENGTH)
	}
	print out $0
}'
