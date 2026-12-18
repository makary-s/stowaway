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
  const binary = path.join(base, '.local', 'bin', 'stowaway')
  const cli = (cwd, ...args) => execFileSync(binary, args, {
    cwd, stdio: 'pipe', env: { ...process.env, PATH: '/usr/bin:/bin' }
  })
  const refresh = () => vscode.commands.executeCommand('stowaway.refresh')
  assert.ok(vscode.workspace.isTrusted)
  assert.ok(fs.existsSync(binary))
  const extension = vscode.extensions.getExtension('makary-s.stowaway')
  const provider = await extension.activate()
  const registered = await vscode.commands.getCommands()
  for (const { command } of extension.packageJSON.contributes.commands) {
    assert.ok(registered.includes(command), 'Missing handler for ' + command)
  }
  const mark = key => provider.provideFileDecoration(vscode.Uri.file(path.join(root, key)))
  function check(key, badge, label, status, color) {
    const value = mark(key)
    assert.ok(value instanceof vscode.FileDecoration, 'Expected decoration on ' + key)
    vscode.FileDecoration.validate?.(value)
    assert.equal(value.badge, badge)
    assert.equal(value.propagate, false)
    assert.equal(value.color?.id, color)
    assert.equal(value.tooltip, 'Stowaway · ' + label + ' · ' + status + ' · Store default')
  }
  if (fs.existsSync(path.join(base, 'disabled'))) {
    assert.equal(await refresh(), '')
    assert.equal(mark('.env'), undefined)
    fs.writeFileSync(path.join(base, 'disabled-passed'), 'Disabled profile passed\n')
    return
  }
  assert.equal(fs.readFileSync(file, 'utf8'), 'original')
  assert.equal(await refresh(), '')

  const folder = 'group/skills'
  check('.env', '🎟↔', 'Independent copy', 'Up to date')
  check(folder, '🎟↔', 'Independent copy', 'Up to date')
  assert.equal(mark('group'), undefined)
  assert.equal(mark('group/skills/item'), undefined)

  cli(root, 'config', 'sync', 'manual')
  fs.writeFileSync(path.join(peer, folder, 'item'), 'incoming')
  cli(peer, 'push', folder)
  assert.ok((await refresh()).includes('1 unavailable'))
  check(folder, '🎟↔', 'Independent copy', 'Newer shared copy available', 'stowaway.outdatedForeground')
  const action = (id, name) => vscode.commands.executeCommand('stowaway.' + id, vscode.Uri.file(path.join(root, name)))
  await action('compare', folder)
  assert.equal(vscode.window.activeTextEditor.document.uri.scheme, 'stowaway-comparison')
  assert.ok(vscode.window.activeTextEditor.document.getText().includes('item'))
  await vscode.commands.executeCommand('workbench.action.closeActiveEditor')
  assert.equal(await action('pull', folder), true)
  assert.equal(fs.readFileSync(path.join(root, folder, 'item'), 'utf8'), 'incoming')
  cli(root, 'link', 'on', folder)
  await refresh()
  check(folder, '🎟🔗', 'Shared link', 'Connected')
  assert.equal(await action('pause', folder), true)
  await refresh()
  check(folder, '🎟Ⅱ', 'Paused link', 'Local copy')
  cli(root, 'link', 'resume', folder)
  cli(peer, 'pull', folder)
  cli(peer, 'link', 'off', '--yes', folder)
  await refresh()
  check(folder, '🎟🔗', 'Shared link', 'Broken link', 'stowaway.conflictForeground')
  cli(root, 'pull', folder)
  await refresh()
  check(folder, '🎟↔', 'Independent copy', 'Up to date')

  const secret = 'stowaway-secret-67248'
  fs.writeFileSync(file, secret)
  const local = await refresh()
  assert.ok(local.includes('1 unpublished') && !local.includes(secret))
  check('.env', '🎟↔', 'Independent copy', 'Unpublished changes', 'stowaway.modifiedForeground')
  fs.writeFileSync(path.join(peer, '.env'), 'other')
  cli(peer, 'push', '.env')
  const conflict = await refresh()
  assert.ok(conflict.includes('1 conflict') && !conflict.includes(secret))
  check('.env', '🎟↔', 'Independent copy', 'Conflict', 'stowaway.conflictForeground')
  assert.ok(fs.readFileSync(file, 'utf8') === secret)

  await action('compare', '.env')
  const diff = vscode.window.tabGroups.activeTabGroup.activeTab.input
  assert.ok(diff instanceof vscode.TabInputTextDiff)
  assert.equal(diff.original.scheme, 'stowaway-comparison')
  assert.equal(diff.modified.scheme, 'stowaway-comparison')
  assert.ok((await vscode.workspace.openTextDocument(diff.original)).getText() === 'other')
  assert.ok((await vscode.workspace.openTextDocument(diff.modified)).getText() === secret)
  await vscode.commands.executeCommand('workbench.action.closeActiveEditor')
  fs.renameSync(binary, binary + '.unavailable')
  assert.ok((await refresh()).includes('unavailable'))
  assert.equal(mark('.env'), undefined)
  assert.equal(mark(folder), undefined)
  const invalid = { schemaVersion: 2, modified: 0, conflicts: 0, unavailable: 0,
    decorations: [{ path: '../peer/.env', strategy: 'copy', status: 'clean', store: 'default' }] }
  fs.writeFileSync(binary, "#!/bin/sh\necho '" + JSON.stringify(invalid) + "'\n", { mode: 0o700 })
  assert.ok((await refresh()).includes('unavailable'))
  assert.equal(mark('../peer/.env'), undefined)
  fs.unlinkSync(binary)
  fs.renameSync(binary + '.unavailable', binary)
  await refresh()
  check('.env', '🎟↔', 'Independent copy', 'Conflict', 'stowaway.conflictForeground')
  fs.writeFileSync(path.join(base, 'passed'), 'VS Code ' + vscode.version + ' editor checks passed\n')
}
