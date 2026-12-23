#!/bin/sh
# Clone, build, install and start TermiNote:
#   curl -fsSL https://raw.githubusercontent.com/bugloper/terminote/master/install.sh | sh
# Run it again to update. Your notes live elsewhere and are not touched.
set -eu

fail() {
	echo "terminote: $*" >&2
	exit 1
}

# Everything is in a function so that a partial download runs nothing.
main() {
	bin_dir="$HOME/.local/bin"

	command -v git >/dev/null 2>&1 || fail "git is required"
	command -v go >/dev/null 2>&1 || fail "Go is required: https://go.dev/dl/"

	src=$(mktemp -d) || fail "could not create a temporary directory"
	trap 'rm -rf "${src:?}"' EXIT
	trap 'exit 1' HUP INT TERM

	echo "Cloning TermiNote..."
	git clone --quiet --depth 1 https://github.com/bugloper/terminote.git "$src/terminote"

	echo "Building (the first build can take a few minutes)..."
	(cd "$src/terminote" && go build -o "$src/bin" ./cmd/terminote)

	mkdir -p "$bin_dir"
	mv -f "$src/bin" "$bin_dir/terminote"
	echo "Installed $bin_dir/terminote"

	case ":$PATH:" in
	*":$bin_dir:"*) ;;
	*) echo "To run it by name, add this to your shell profile: export PATH=\"\$HOME/.local/bin:\$PATH\"" ;;
	esac

	# Under 'curl | sh' stdin is the script, so give the app the real terminal.
	if [ -t 1 ] && (: </dev/tty) 2>/dev/null; then
		"$bin_dir/terminote" </dev/tty
	else
		echo "Start it with: $bin_dir/terminote"
	fi
}

main
