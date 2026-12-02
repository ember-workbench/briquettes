#!/usr/bin/env bash
# Derive names only for Helm; the OCI image owns the skill contents.
set -euo pipefail
shopt -s nullglob

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd -P)"
chart="$repo_root/charts/briquettes"
skills="$repo_root/skills"
readonly index_relative_path="files/skill-bindings.json"
readonly skill_filename="SKILL.md"
readonly valid_name='^[a-z0-9]+(-[a-z0-9]+)*$'

while (($#)); do
  case "$1" in
    --chart|--skills)
      if (($# < 2)); then
        echo "Missing value for $1" >&2
        exit 1
      fi
      case "$1" in
        --chart) chart="$2" ;;
        --skills) skills="$2" ;;
      esac
      shift 2
      ;;
    *) echo "Usage: bash scripts/prepare-chart.sh [--chart directory] [--skills directory]" >&2; exit 1 ;;
  esac
done

skills="$(cd "$skills" && pwd -P)"
[[ -d "$skills/agents" ]] || { echo "Missing agent selection directory: $skills/agents" >&2; exit 1; }
index=''
role_separator=''
for role_dir in "$skills/agents/"*; do
  role="${role_dir##*/}"
  if [[ ! -d "$role_dir" || ! "$role" =~ $valid_name ]]; then
    echo "Invalid agent folder: $role_dir" >&2
    exit 1
  fi
  index+="$role_separator\"$role\":["
  skill_separator=''
  for selection in "$role_dir/"*; do
    skill="${selection##*/}"
    if [[ ! -L "$selection" || ! "$skill" =~ $valid_name ]]; then
      echo "Invalid skill selection: $selection" >&2
      exit 1
    fi
    link="$(readlink "$selection")"
    if [[ "$link" == /* ]]; then
      echo "Skill selection must use a relative link: $selection" >&2
      exit 1
    fi
    target="$(cd "$selection" && pwd -P)"
    if [[ "$target" != "$skills/"* || ! -f "$target/$skill_filename" ]]; then
      echo "Skill selection must target a skill within $skills: $selection" >&2
      exit 1
    fi
    # Validated names contain no JSON metacharacters.
    index+="$skill_separator\"$skill\""
    skill_separator=','
  done
  index+=']'
  role_separator=','
done
mkdir -p "$chart/files"
printf '{%s}\n' "$index" > "$chart/$index_relative_path"
