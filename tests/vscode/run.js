const assert = require('node:assert/strict')
const { execFileSync } = require('node:child_process')
const fs = require('node:fs')
const path = require('node:path')
const vscode = require('vscode')

exports.run = async () => {
  const root = vscode.workspace.workspaceFolders[0].uri.fsPath
  const base = path.dirname(root)
  const file = path.join(root, '.env')
  const peer = path.join(base, 'peer')
  const binary = path.join(base, 'trusted CLI')
  const cli = (cwd, ...args) => execFileSync(binary, args, { cwd, stdio: 'pipe' })
  const refresh = () => vscode.commands.executeCommand('stowaway.refresh')
  assert.ok(vscode.workspace.isTrusted)
  assert.ok(fs.existsSync(binary))
  const extension = vscode.extensions.getExtension('makary-s.stowaway')
  await extension.activate()
  if (fs.existsSync(path.join(base, 'disabled'))) {
    assert.equal(await refresh(), '')
    fs.writeFileSync(path.join(base, 'disabled-passed'), 'Disabled profile passed\n')
    return
  }
  assert.equal(fs.readFileSync(file, 'utf8'), 'original')
  assert.equal(await refresh(), '')

  const secret = 'stowaway-secret-67248'
  fs.writeFileSync(file, secret)
  const local = await refresh()
  assert.ok(local.includes('1 unpublished') && !local.includes(secret))
  cli(root, 'config', 'sync', 'manual')
  fs.writeFileSync(path.join(peer, '.env'), 'other')
  cli(peer, 'push', '.env')
  const conflict = await refresh()
  assert.ok(conflict.includes('1 conflict') && !conflict.includes(secret))
  assert.ok(fs.readFileSync(file, 'utf8') === secret)

  fs.renameSync(binary, binary + '.unavailable')
  assert.ok((await refresh()).includes('unavailable'))
  fs.renameSync(binary + '.unavailable', binary)
  fs.writeFileSync(path.join(base, 'passed'), 'VS Code ' + vscode.version + ' editor checks passed\n')
}
