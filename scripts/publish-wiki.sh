#!/usr/bin/env bash
# Publish docs/wiki/ to the GitHub project wiki.
#
# One-time prerequisite: on GitHub, open the repo's "Wiki" tab and click
# "Create the first page" → Save. That initializes the wiki git repo. After
# that, run this script any time to (re)publish the wiki from docs/wiki/.
#
# Usage: scripts/publish-wiki.sh [owner/repo]
set -euo pipefail

REPO="${1:-luthav/salmonprotocol}"
BASE="https://github.com/${REPO}"
WIKI_REMOTE="git@github.com:${REPO}.wiki.git"

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
SRC="$ROOT/docs/wiki"
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT

echo "Building wiki from $SRC for $REPO …"
cp "$SRC"/*.md "$WORK/"

# Transform links for the wiki environment:
#  - internal page links: drop the .md suffix         (Foo.md)        -> (Foo)
#  - source links to the repo: ../../<path>.md         -> blob URL
#                              ../../<path>            -> tree URL
for f in "$WORK"/*.md; do
  sed -i -E \
    -e "s#\]\(\.\./\.\./([^)]+\.md)\)#](${BASE}/blob/main/\1)#g" \
    -e "s#\]\(\.\./\.\./([^)]+)\)#](${BASE}/tree/main/\1)#g" \
    -e "s#\]\(([A-Za-z0-9-]+)\.md\)#](\1)#g" \
    "$f"
done

# Navigation sidebar + footer.
cat > "$WORK/_Sidebar.md" <<EOF
### 🐟 Salmon Protocol

**Client Wiki**

- [Home](Home)
- [Client Concepts](Client-Concepts)
- [Python Client](Python-Client)
- [TypeScript Client](TypeScript-Client)
- [Wire Protocol](Wire-Protocol)
- [Writing a New Client](Writing-a-New-Client)

---
[← Repository](${BASE}) · [Deployment](${BASE}/blob/main/DEPLOYMENT.md)
EOF

cat > "$WORK/_Footer.md" <<EOF
Salmon Protocol · [MIT License](${BASE}/blob/main/LICENSE) · generated from \`docs/wiki/\`
EOF

cd "$WORK"
git init -q
git add -A
git commit -q -m "docs: publish client wiki from docs/wiki/"
git branch -M master
git remote add origin "$WIKI_REMOTE"

echo "Pushing to $WIKI_REMOTE …"
if git push -f -u origin master; then
  echo "✓ Wiki published: ${BASE}/wiki"
else
  cat <<'MSG'

✗ Push failed. The wiki repo likely isn't initialized yet.
  Enable it once: GitHub repo → Wiki tab → "Create the first page" → Save.
  Then re-run this script.
MSG
  exit 1
fi
