# Keep ordinary command children in kagent's process group.
exec 2>&1
cleanup() {
    trap '' TERM
    kill -TERM -- "-$$" 2>/dev/null || :
}
trap cleanup EXIT
trap 'exit 143' TERM
trap 'exit 130' INT
"$@"
