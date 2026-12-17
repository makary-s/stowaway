const { execFile } = require('node:child_process')
const path = require('node:path')

const UNAVAILABLE = { modified: 0, conflicts: 0, unavailable: 1 }

function summary(output) {
  if (!output.trim()) return { modified: 0, conflicts: 0, unavailable: 0 }
  try {
    const { schemaVersion, modified, conflicts, unavailable } = JSON.parse(output)
    if (schemaVersion === 2 && [modified, conflicts, unavailable].every(n => Number.isSafeInteger(n) && n >= 0)) {
      return { modified, conflicts, unavailable }
    }
  } catch {
    // Never surface CLI output or subprocess errors, which may contain secrets.
  }
  return UNAVAILABLE
}

async function event(binary, cwd, kind) {
  if (!path.isAbsolute(binary)) return UNAVAILABLE
  const options = { cwd, maxBuffer: 16384 }
  if (kind === 'notify') options.timeout = 30000
  return new Promise(resolve => {
    const child = execFile(binary, ['event', kind, '--json'], options, (err, output) => {
      resolve(err ? UNAVAILABLE : summary(output))
    })
    child.stdin?.end()
  }).catch(() => UNAVAILABLE)
}

module.exports = { event }
