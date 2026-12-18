const fs = require('node:fs')
const os = require('node:os')
const path = require('node:path')
const { workspace } = require('vscode')

// Follow links one hop at a time. A link inside the workspace could otherwise
// redirect an apparently trusted command to any executable outside the project.
function trusted(candidate, roots, automatic = false, directory = false) {
  if (!path.isAbsolute(candidate) || candidate.split(path.sep).includes('..')) return ''
  try {
    let current = path.parse(candidate).root
    let parts = candidate.split(path.sep).filter(Boolean)
    let hops = 0
    while (parts.length) {
      current = path.join(current, parts.shift())
      const info = fs.lstatSync(current)
      if (info.uid !== 0 && info.uid !== process.getuid()) return ''
      if (roots.some(root => root.dev === info.dev && root.ino === info.ino)) return ''
      // Opening only a service folder does not make its parent checkout
      // a safe source of executables on PATH.
      // Homebrew itself is a Git checkout. Arc can use a global ~/.arcignore.
      if (automatic && info.isDirectory()) {
        const brewRoot = process.platform === 'darwin' && current === '/opt/homebrew'
        if (!brewRoot && fs.lstatSync(path.join(current, '.git'), { throwIfNoEntry: false })) return ''
        if (current !== os.homedir() && fs.lstatSync(path.join(current, '.arcignore'), { throwIfNoEntry: false })) return ''
      }
      if (info.isSymbolicLink()) {
        if (++hops > 40) return ''
        const target = fs.readlinkSync(current)
        current = path.isAbsolute(target) ? path.parse(target).root : path.dirname(current)
        parts = target.split(path.sep).filter(Boolean).concat(parts)
        continue
      }
      // A root-owned sticky ancestor such as /tmp protects a private child.
      const sticky = parts.length > 1 && info.uid === 0 && (info.mode & 0o1000)
      // Homebrew permits the macOS admin group to update its bin directory.
      const brew = process.platform === 'darwin' && info.gid === 80 && current.startsWith('/opt/homebrew/')
      if ((info.mode & (brew ? 0o002 : 0o022)) && !sticky) return ''
      if (parts.length || directory ? !info.isDirectory() : !info.isFile()) return ''
    }
    if (directory ? !fs.statSync(current).isDirectory() : !fs.statSync(current).isFile()) return ''
    fs.accessSync(current, fs.constants.X_OK)
    return current
  } catch {
    return ''
  }
}

function workspaceRoots() {
  const roots = []
  for (const { uri } of workspace.workspaceFolders ?? []) {
    if (uri.scheme !== 'file') continue
    try {
      roots.push(fs.statSync(uri.fsPath))
    } catch {
      return undefined
    }
  }
  return roots
}

function childEnvironment() {
  // A trusted CLI also launches Git and optional provider tools by name.
  const roots = workspaceRoots()
  const dirs = new Set(['/usr/bin', '/bin', '/usr/sbin', '/sbin'])
  if (roots) {
    for (const dir of new Set((process.env.PATH ?? '').split(path.delimiter))) {
      if (dirs.has(dir)) continue
      const safe = trusted(dir, roots, true, true)
      if (safe) dirs.add(safe)
    }
  }
  return { ...process.env, PATH: [...dirs].join(path.delimiter) }
}

function binaryPath() {
  if (!workspace.isTrusted || !process.getuid) return ''
  const config = workspace.getConfiguration('stowaway.v2')
  if (config.inspect('enabled')?.globalValue === false) return ''
  const explicit = config.inspect('executablePath')?.globalValue
  const roots = workspaceRoots()
  if (!roots) return ''
  if (explicit !== undefined && explicit !== '') {
    return typeof explicit === 'string' ? trusted(explicit, roots) : ''
  }
  const dirs = [path.join(os.homedir(), '.local', 'bin'), ...(process.env.PATH ?? '').split(path.delimiter)]
  for (const dir of dirs) {
    if (!path.isAbsolute(dir) || dir.split(path.sep).includes('..')) continue
    const binary = trusted(path.join(dir, 'stowaway'), roots, true)
    if (binary) return binary
  }
  return ''
}

module.exports = { binaryPath, childEnvironment }
