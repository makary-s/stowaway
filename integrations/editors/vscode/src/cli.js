const { execFile } = require('node:child_process')
const path = require('node:path')

const EMPTY = { modified: 0, conflicts: 0, unavailable: 0, decorations: [] }
const UNAVAILABLE = { ...EMPTY, unavailable: 1 }

const VALID_STATUS = {
  copy: ['clean', 'modified', 'outdated', 'conflict'],
  link: ['linked', 'broken'],
  paused: ['paused']
}

function summary(output) {
  if (!output.trim()) return EMPTY
  try {
    const { schemaVersion, modified, conflicts, unavailable, decorations } = JSON.parse(output)
    if (schemaVersion !== 2 || !Array.isArray(decorations) ||
        ![modified, conflicts, unavailable].every(n => Number.isSafeInteger(n) && n >= 0)) return UNAVAILABLE
    const seen = new Set()
    const rows = []
    for (const { path, strategy, status, store } of decorations) {
      if (typeof path !== 'string' || /[\\\x00-\x1f\x7f\uD800-\uDFFF]|^[a-z]:/iu.test(path) ||
          path.split('/').some(part => !part || part === '.' || part === '..') || seen.has(path) ||
          typeof store !== 'string' || !/^[A-Za-z0-9][A-Za-z0-9._-]*$/.test(store) ||
          typeof strategy !== 'string' || !Object.hasOwn(VALID_STATUS, strategy) ||
          !VALID_STATUS[strategy].includes(status)) return UNAVAILABLE
      seen.add(path)
      rows.push({ path, strategy, status, store })
    }
    return { modified, conflicts, unavailable, decorations: rows }
  } catch {
    // Never surface CLI output or subprocess errors, which may contain secrets.
    return UNAVAILABLE
  }
}

async function event(binary, cwd, kind, nested) {
  if (!path.isAbsolute(binary)) return UNAVAILABLE
  const options = { cwd, maxBuffer: 4 * 1024 * 1024 }
  if (kind === 'notify') options.timeout = 30000
  return new Promise(resolve => {
    const child = execFile(binary, ['editor', kind, '--json', '--', ...nested], options, (err, output) => {
      resolve(err ? UNAVAILABLE : summary(output))
    })
    child.stdin?.end()
  }).catch(() => UNAVAILABLE)
}

module.exports = { event }
