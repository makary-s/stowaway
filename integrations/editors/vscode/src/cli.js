const { execFile } = require('node:child_process')
const path = require('node:path')
const { workspace } = require('vscode')

function configuration() {
  return workspace.getConfiguration('stowaway')
}

// A nonzero exit can still carry individual results from a partial operation.
// Never log the arguments, raw output or execFile error: they may contain secrets.
function run(cwd, args) {
  const binary = configuration().get('executablePath')
  if (!binary || (!path.isAbsolute(binary) && binary.includes('/'))) {
    throw new Error('Choose an absolute path in Stowaway: Executable Path.')
  }
  const options = { cwd, maxBuffer: 16 * 1024 * 1024 }
  // Only time out reads. A write may start with a flag or a path.
  if (['config', 'status', 'diff', 'show'].includes(args[0])) options.timeout = 30000
  return new Promise((resolve, reject) => {
    const child = execFile(binary, args, options, (err, stdout) => {
      if (err && typeof err.code !== 'number') {
        const message = err.code === 'ENOENT' ? 'CLI not found. Install Stowaway or select the executable.'
          : err.killed ? 'The CLI timed out or exceeded the response size limit.'
          : 'Cannot run the CLI. Check its path and permissions.'
        return reject(Object.assign(new Error(message), { code: err.code }))
      }
      if (!err && args[0] === 'config' && path.isAbsolute(stdout.trimEnd())) {
        return resolve(stdout.trimEnd())
      }
      let reply
      try { reply = JSON.parse(stdout) } catch { /* Invalid response */ }
      if (reply?.schemaVersion !== 1) {
        return reject(Object.assign(new Error('Unsupported CLI response. Update Stowaway.'), { code: 'unsupported' }))
      }
      if (reply.error) return reject(Object.assign(new Error(reply.error.message), { code: reply.error.code }))
      if (args[0] === 'status' && (!Array.isArray(reply.files) ||
          reply.files.some(file => file?.kind !== 'file' && file?.kind !== 'directory' &&
            !(file?.kind === 'unknown' && file.type === 'broken')))) {
        return reject(Object.assign(new Error('Invalid status response. Check the entry types and update the Stowaway CLI.'), { code: 'unsupported' }))
      }
      if (err && !reply.results && !reply.files) return reject(new Error('The operation failed. Refresh to check the files.'))
      resolve(reply)
    })
    child.stdin?.end()
  })
}

function storeFlag(store) {
  return store ? ['-s', store] : []
}

module.exports = { run, configuration, storeFlag }
