#!/usr/bin/env bash
# Adds the helper command and long description MyGo cannot express in mygo.json.
#
# Both packages put it on PATH as /usr/bin/<name>-cli, a relative link into
# /opt/<name>/bin, so the package manager owns and removes it.
#
# Usage: scripts/linux-package-extras.sh dist/linux-amd64 [dist/linux-arm64 ...]

set -euo pipefail

if (($# == 0)); then
	echo "usage: $0 <directory with .deb and .rpm packages>..." >&2
	exit 2
fi

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
rpmdb=$tmp/rpmdb
rpm --dbpath "$rpmdb" --initdb

description='Capture, inspect and replay HTTP and HTTPS traffic. Edit requests,
mock responses and run API collections from the desktop or command line.'

add_deb_extras() {
	local deb=$1 dir=$tmp/deb out=$tmp/out.deb name
	name=$(dpkg-deb -f "$deb" Package)
	if [[ -z $name ]]; then
		echo "$deb has no package name" >&2
		return 1
	fi
	rm -rf "$dir"
	dpkg-deb -R "$deb" "$dir"
	# Keep the summary from linux.comment and replace MyGo's boilerplate.
	awk -v text="$description" '
		/^Description:/ { print; gsub(/\n/, "\n ", text); print " " text; skip = 1; next }
		skip && /^[ \t]/ { next }
		{ skip = 0; print }
	' "$dir/DEBIAN/control" >"$tmp/control"
	mv "$tmp/control" "$dir/DEBIAN/control"
	mkdir -p "$dir/usr/bin"
	ln -sfn "../../opt/$name/bin/$name-cli" "$dir/usr/bin/$name-cli"
	dpkg-deb --build --root-owner-group "$dir" "$out" >/dev/null
	mv "$out" "$deb"
}

# rpmbuild needs the package's fields and files; MyGo's builder cannot add a
# second command link, so rebuild the same payload with one.
add_rpm_extras() {
	local rpm work root
	rpm=$(realpath "$1")
	work=$tmp/rpm
	root=$work/root
	rm -rf "$work"
	mkdir -p "$root" "$work"/{BUILD,BUILDROOT,RPMS,SOURCES,SPECS,SRPMS}

	local name version release arch license summary packager
	name=$(rpm --dbpath "$rpmdb" -qp --qf '%{NAME}' "$rpm")
	version=$(rpm --dbpath "$rpmdb" -qp --qf '%{VERSION}' "$rpm")
	release=$(rpm --dbpath "$rpmdb" -qp --qf '%{RELEASE}' "$rpm")
	arch=$(rpm --dbpath "$rpmdb" -qp --qf '%{ARCH}' "$rpm")
	license=$(rpm --dbpath "$rpmdb" -qp --qf '%{LICENSE}' "$rpm")
	summary=$(rpm --dbpath "$rpmdb" -qp --qf '%{SUMMARY}' "$rpm")
	packager=$(rpm --dbpath "$rpmdb" -qp --qf '%{PACKAGER}' "$rpm")

	(
		cd "$root"
		rpm2cpio "$rpm" | cpio -idm --quiet
	)

	mkdir -p "$root/usr/bin"
	ln -sfn "../../opt/$name/bin/$name-cli" "$root/usr/bin/$name-cli"

	local spec=$work/SPECS/$name.spec
	{
		echo "Name: $name"
		echo "Version: $version"
		echo "Release: $release"
		echo "Summary: ${summary//%/%%}"
		echo "License: $license"
		if [[ $packager != "(none)" ]]; then
			echo "Packager: $packager"
		fi
		echo "AutoReqProv: no"
		# Keep the binaries MyGo built: rpmbuild's default brp-strip would
		# rewrite every file, and the host strip cannot read aarch64 ELF.
		echo '%global __os_install_post %{nil}'
		echo '%global debug_package %{nil}'
		rpm --dbpath "$rpmdb" -qpR "$rpm" | while IFS= read -r dep; do
			case "$dep" in
			rpmlib\(*\) | "/bin/sh") ;;
			*) echo "Requires: $dep" ;;
			esac
		done
		echo
		echo "%description"
		printf '%s\n' "$description" | sed 's/%/%%/g'
		echo
		echo "%install"
		echo 'mkdir -p %{buildroot}'
		echo "cp -a $root/. %{buildroot}/"
		# MyGo's builder records epoch mtimes for directories; rpmbuild would
		# otherwise use the extraction time.
		echo 'find %{buildroot} -type d -exec touch -d @0 {} +'
		echo
		echo "%files"
		echo "/opt/$name"
		echo "/usr/bin/$name-cli"
		rpm --dbpath "$rpmdb" -qpl "$rpm" | while IFS= read -r path; do
			case "$path" in
			"/opt/$name" | "/opt/$name/"* | "/usr/bin/$name-cli") ;;
			*) echo "$path" ;;
			esac
		done
	} >"$spec"

	rpmbuild -bb --target "$arch" --define "_topdir $work" --define "_buildrootdir $work/BUILDROOT" "$spec" >/dev/null
	local built
	built=$(find "$work/RPMS" -type f -name '*.rpm' -print -quit)
	mv "$built" "$rpm"
}

found=0
for root in "$@"; do
	[ -d "$root" ] || continue
	while IFS= read -r -d '' file; do
		found=1
		add_deb_extras "$file"
	done < <(find "$root" -maxdepth 1 -type f -name '*.deb' -print0)
	while IFS= read -r -d '' file; do
		found=1
		add_rpm_extras "$file"
	done < <(find "$root" -maxdepth 1 -type f -name '*.rpm' -print0)
done

if ((found == 0)); then
	echo "$0: no .deb or .rpm packages found" >&2
	exit 1
fi
