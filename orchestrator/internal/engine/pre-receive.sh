#!/bin/sh
# Decides whether a push to a project's repository is taken (engine/code.go).
# What it prints is shown to the person who pushes.
main=refs/heads/main
while read -r old new ref; do
	if [ "$ref" != "$main" ]; then
		echo "A project has one branch, main. Push with: git push <remote> HEAD:main"
		exit 1
	fi
	case "$new" in *[!0]*) ;; *)
		echo "The main branch cannot be deleted."
		exit 1
		;;
	esac
	case "$old" in *[!0]*) ;; *) continue ;; esac
	if [ -z "$MAY_REPLACE" ] && ! git merge-base --is-ancestor "$old" "$new"; then
		echo "The project has work that yours does not contain. Get it first: git pull <remote> main"
		exit 1
	fi
done
