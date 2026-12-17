const { commands, StatusBarAlignment, ThemeColor, window, workspace } = require('vscode')
const { event } = require('./cli')

function setting(name) {
  return workspace.getConfiguration('stowaway.v2').inspect(name)?.globalValue
}

function activate(context) {
  const item = window.createStatusBarItem('stowaway', StatusBarAlignment.Left, 5)
  item.name = 'Stowaway'
  item.command = 'stowaway.refresh'
  let pending = Promise.resolve()
  let disposed = false

  async function update(opening) {
    const binary = setting('executablePath')
    if (disposed || !workspace.isTrusted || !binary) {
      item.hide()
      return ''
    }
    const totals = { modified: 0, conflicts: 0, unavailable: 0 }
    for (const folder of workspace.workspaceFolders ?? []) {
      if (folder.uri.scheme !== 'file') continue
      if (disposed || setting('executablePath') !== binary || !workspace.isTrusted) return ''
      const enter = opening.some(entry => entry.uri.toString() === folder.uri.toString()) && setting('syncOnOpen') === true
      const counts = await event(binary, folder.uri.fsPath, enter ? 'enter' : 'notify')
      for (const name of Object.keys(totals)) totals[name] += counts[name]
    }
    if (disposed || setting('executablePath') !== binary) return ''
    const parts = []
    if (totals.conflicts) parts.push(totals.conflicts + (totals.conflicts === 1 ? ' conflict' : ' conflicts'))
    if (totals.modified) parts.push(totals.modified + ' unpublished')
    if (totals.unavailable) parts.push(totals.unavailable + ' unavailable')
    if (!parts.length) {
      item.hide()
      return ''
    }
    item.text = '$(stowaway-ticket) ' + parts.join(' · ')
    item.backgroundColor = totals.conflicts ? new ThemeColor('statusBarItem.warningBackground') : undefined
    item.tooltip = 'Click to refresh. Run stowaway status and stowaway diff to inspect changes. For unavailable updates, check the CLI path and run stowaway doctor.'
    item.show()
    return item.text
  }

  function refresh(opening = []) {
    pending = pending.then(() => update(opening))
    return pending
  }

  context.subscriptions.push(
    { dispose() { disposed = true } },
    item,
    commands.registerCommand('stowaway.refresh', () => refresh()),
    workspace.onDidChangeWorkspaceFolders(change => refresh(change.added)),
    workspace.onDidSaveTextDocument(doc => {
      if (workspace.getWorkspaceFolder(doc.uri)) refresh()
    }),
    workspace.onDidChangeConfiguration(change => {
      if (change.affectsConfiguration('stowaway.v2')) refresh()
    }),
    window.onDidChangeWindowState(state => { if (state.focused) refresh() })
  )
  return refresh(workspace.workspaceFolders ?? [])
}

module.exports = { activate }
