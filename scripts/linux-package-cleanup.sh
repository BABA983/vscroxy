#!/usr/bin/env bash
# Adds the uninstall cleanup MyGo v0.11.1 cannot express in mygo.json.
#
# Settings -> General -> Command-line tool creates /usr/local/bin/vscroxy-cli,
# outside the file list of both packages. A package postrm/%preun removes it,
# but only when it is the app's own symlink into /opt/vscroxy/bin; a link the
# user made to something else is left alone.
#
# Usage: scripts/linux-package-cleanup.sh dist/linux-amd64 [dist/linux-arm64 ...]

set -euo pipefail

if (($# == 0)); then
	echo "usage: $0 <directory with .deb and .rpm packages>..." >&2
	exit 2
fi

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
rpmdb=$tmp/rpmdb
rpm --dbpath "$rpmdb" --initdb

cleanup_script() {
	cat <<'EOF'
# Deb passes remove/purge; RPM passes 0 only when no version remains.
if [ "$1" = 0 ] || [ "$1" = remove ] || [ "$1" = purge ]; then
	if [ -L /usr/local/bin/vscroxy-cli ]; then
		target=$(readlink /usr/local/bin/vscroxy-cli 2>/dev/null || true)
		if [ "$target" = "/opt/vscroxy/bin/vscroxy-cli" ]; then
			rm -f /usr/local/bin/vscroxy-cli
		fi
	fi
fi
EOF
}

add_deb_postrm() {
	local deb=$1 dir=$tmp/deb out=$tmp/out.deb
	rm -rf "$dir"
	dpkg-deb -R "$deb" "$dir"
	cleanup_script >"$dir/DEBIAN/postrm"
	chmod 0755 "$dir/DEBIAN/postrm"
	dpkg-deb --build --root-owner-group "$dir" "$out" >/dev/null
	mv "$out" "$deb"
}

# rpmbuild needs the package's fields and files; MyGo's builder has no
# scriptlet option, so rebuild the same payload with one.
add_rpm_postun() {
	local rpm work root
	rpm=$(realpath "$1")
	work=$tmp/rpm
	root=$work/root
	rm -rf "$work"
	mkdir -p "$root" "$work"/{BUILD,BUILDROOT,RPMS,SOURCES,SPECS,SRPMS}

	local name version release arch license summary description packager
	name=$(rpm --dbpath "$rpmdb" -qp --qf '%{NAME}' "$rpm")
	version=$(rpm --dbpath "$rpmdb" -qp --qf '%{VERSION}' "$rpm")
	release=$(rpm --dbpath "$rpmdb" -qp --qf '%{RELEASE}' "$rpm")
	arch=$(rpm --dbpath "$rpmdb" -qp --qf '%{ARCH}' "$rpm")
	license=$(rpm --dbpath "$rpmdb" -qp --qf '%{LICENSE}' "$rpm")
	summary=$(rpm --dbpath "$rpmdb" -qp --qf '%{SUMMARY}' "$rpm")
	description=$(rpm --dbpath "$rpmdb" -qp --qf '%{DESCRIPTION}' "$rpm")
	packager=$(rpm --dbpath "$rpmdb" -qp --qf '%{PACKAGER}' "$rpm")

	(
		cd "$root"
		rpm2cpio "$rpm" | cpio -idm --quiet
	)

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
		rpm --dbpath "$rpmdb" -qpl "$rpm" | while IFS= read -r path; do
			case "$path" in
			"/opt/$name" | "/opt/$name/"*) ;;
			*) echo "$path" ;;
			esac
		done
		echo
		echo "%preun"
		cleanup_script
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
		add_deb_postrm "$file"
	done < <(find "$root" -maxdepth 1 -type f -name '*.deb' -print0)
	while IFS= read -r -d '' file; do
		found=1
		add_rpm_postun "$file"
	done < <(find "$root" -maxdepth 1 -type f -name '*.rpm' -print0)
done

if ((found == 0)); then
	echo "$0: no .deb or .rpm packages found" >&2
	exit 1
fi
