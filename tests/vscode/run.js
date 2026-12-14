const assert = require('node:assert/strict')
const fs = require('node:fs')
const path = require('node:path')
const vscode = require('vscode')

exports.run = async () => {
  let timer
  try {
    await Promise.race([exercise(), new Promise((_, reject) => {
      timer = setTimeout(() => reject(new Error('Timed out waiting for the editor scenario')), 45000)
    })])
  } finally { clearTimeout(timer) }
}

async function exercise() {
  const root = vscode.workspace.workspaceFolders[0].uri.fsPath
  assert.ok(fs.existsSync(path.join(root, '.stowaway-disposable')))
  assert.ok(vscode.workspace.isTrusted)
  const extension = vscode.extensions.getExtension('makary-s.stowaway')
  await extension.activate()
  const file = vscode.Uri.file(path.join(root, 'test[1].private'))
  const invoke = (name, ...args) => {
    console.log('Checking stowaway.' + name)
    return vscode.commands.executeCommand('stowaway.' + name, ...args)
  }
  await invoke('refresh')
  await invoke('link', file)
  assert.ok(fs.lstatSync(file.fsPath).isSymbolicLink())
  fs.unlinkSync(file.fsPath)
  await invoke('restore', vscode.Uri.file(root))
  assert.ok(fs.lstatSync(file.fsPath).isSymbolicLink())
  assert.ok(!fs.lstatSync(path.join(root, 'test1.private')).isSymbolicLink())
  await invoke('unlinkKeep', file)
  assert.ok(!fs.lstatSync(file.fsPath).isSymbolicLink())
  fs.writeFileSync(file.fsPath, 'new')
  await invoke('compare', file)
  const tab = vscode.window.tabGroups.activeTabGroup.activeTab
  assert.ok(tab.input instanceof vscode.TabInputTextDiff)
  assert.equal(tab.input.modified.fsPath, file.fsPath)
  assert.equal((await vscode.workspace.openTextDocument(tab.input.original)).getText(), 'original')

  // A folder named after a command must still be passed as a literal path.
  const folder = vscode.Uri.file(path.join(root, 'drop'))
  const child = path.join(folder.fsPath, 'settings.json')
  fs.mkdirSync(folder.fsPath)
  fs.writeFileSync(child, '{}')
  await invoke('link', folder)
  assert.ok(fs.lstatSync(folder.fsPath).isSymbolicLink())
  assert.ok(fs.lstatSync(child).isFile())
  fs.unlinkSync(folder.fsPath)
  await invoke('restore', vscode.Uri.file(root))
  assert.ok(fs.lstatSync(folder.fsPath).isSymbolicLink())
  await invoke('unlinkKeep', folder)
  assert.ok(fs.lstatSync(folder.fsPath).isDirectory())
  fs.writeFileSync(child, '{"changed":true}')
  await invoke('compare', folder)
  const summary = vscode.window.activeTextEditor.document
  assert.equal(summary.uri.scheme, 'stowaway-shared')
  assert.match(summary.getText(), /settings\.json/)
  fs.writeFileSync(path.join(root, '.passed'), 'Stowaway editor checks passed\n')
}
