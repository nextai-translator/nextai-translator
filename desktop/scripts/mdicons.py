# Builds internal/gui/mdicons.txt.gz from react-icons' Material Design
# icons, the set the Tauri app's action icons come from:
#
#   python3 scripts/mdicons.py ../node_modules/react-icons/md/index.js \
#       internal/gui/mdicons.txt.gz

import json, re, sys, gzip, collections
src, out = sys.argv[1], sys.argv[2]
pat = re.compile(r'^module\.exports\.(Md\w+) = function \w+ \(props\) \{\n  return GenIcon\((.*)\)\(props\);$', re.M)
text = open(src).read()
icons = {m.group(1): json.loads(m.group(2)) for m in pat.finditer(text)}
attrs, tags, vbs, svgattrs = collections.Counter(), collections.Counter(), collections.Counter(), collections.Counter()
def kebab(k):
    return re.sub(r'[A-Z]', lambda m: '-' + m.group(0).lower(), k)
def esc(v): return str(v).replace('&','&amp;').replace('"','&quot;').replace('<','&lt;')
def render(n):
    tags[n['tag']] += 1
    a = ''.join(' %s="%s"' % (kebab(k), esc(v)) for k, v in n['attr'].items())
    for k in n['attr']: attrs[k] += 1
    kids = ''.join(render(c) for c in n.get('child', []))
    return '<%s%s>%s</%s>' % (n['tag'], a, kids, n['tag']) if kids else '<%s%s/>' % (n['tag'], a)
lines = []
for name in sorted(icons, key=lambda s: s.encode('utf-16-be')):
    t = icons[name]
    assert t['tag'] == 'svg'
    vbs[t['attr'].get('viewBox')] += 1
    for k in t['attr']: svgattrs[k] += 1
    inner = ''.join(render(c) for c in t['child'])
    lines.append(name + '\t' + inner)
data = ('\n'.join(lines) + '\n').encode()
with gzip.GzipFile(out, 'wb', mtime=0, compresslevel=9) as f: f.write(data)
print(len(icons), len(data), dict(vbs), dict(svgattrs), dict(tags), dict(attrs), file=sys.stderr)
