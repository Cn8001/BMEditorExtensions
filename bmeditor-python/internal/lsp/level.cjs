// Loaded into basedpyright before its own code. In a project whose
// configuration names no typeCheckingMode it ignores the editor's and takes
// "recommended", which asks for a type everywhere. This shows it the file
// with the level of the extension's setting in it; the file stays as it is,
// and which level reports what stays basedpyright's own. With force the
// level, picked for this project in the editor, replaces the file's.
const fs = require('fs')
const path = require('path')
const { BMEDITOR_PYTHON_ROOT: root, BMEDITOR_PYTHON_LEVEL: level, BMEDITOR_PYTHON_FORCE: force } = process.env

function toml(text) {
  const lines = text.split('\n')
  const head = lines.findIndex((l) => /^\s*\[\s*tool\s*\.\s*(based)?pyright\s*\]/.test(l))
  if (head < 0) return text
  let end = lines.findIndex((l, i) => i > head && /^\s*\[\[?\s*[\w"'.-]+\s*\]\]?\s*(#.*)?$/.test(l.trimEnd()))
  if (end < 0) end = lines.length
  const at = lines.findIndex((l, i) => i > head && i < end && /^\s*typeCheckingMode\s*=/.test(l))
  if (at >= 0) {
    if (force) lines[at] = `typeCheckingMode = "${level}"`
    return lines.join('\n')
  }
  // What it extends may name one.
  if (!force && lines.slice(head, end).some((l) => /^\s*extends\s*=/.test(l))) return text
  lines.splice(head + 1, 0, `typeCheckingMode = "${level}"`)
  return lines.join('\n')
}

function json(text) {
  const named = /^([^\n]*?)"typeCheckingMode"\s*:\s*"[^"]*"/m
  const m = named.exec(text)
  if (m && !m[1].includes('//')) return force ? text.replace(named, `$1"typeCheckingMode": "${level}"`) : text
  if (!force && /^\s*"extends"\s*:/m.test(text)) return text
  return text.replace(/^((?:\s|\/\/[^\n]*\n|\/\*[^]*?\*\/)*\{)/, `$1"typeCheckingMode": "${level}",`)
}

if (root && level) {
  const same = (p) => (process.platform === 'linux' ? p : p.toLowerCase())
  const real = (p) => {
    try {
      return same(fs.realpathSync.native(p))
    } catch {
      return same(path.resolve(p))
    }
  }
  const files = { 'pyproject.toml': toml, 'pyrightconfig.json': json }
  const home = real(root)
  const read = fs.readFileSync
  fs.readFileSync = function (file, ...rest) {
    const out = read.call(this, file, ...rest)
    if (typeof file !== 'string') return out
    const change = files[path.basename(file)]
    if (!change || real(path.dirname(file)) !== home) return out
    return typeof out === 'string' ? change(out) : Buffer.from(change(out.toString('utf8')))
  }
}
