const { commands, EventEmitter, FileDecoration, Uri, StatusBarAlignment, ThemeColor, window, workspace } = require('vscode')
const { event } = require('./cli')
const { binaryPath } = require('./discovery')
const { registerActions, updateMenus } = require('./actions')

function setting(name) {
  return workspace.getConfiguration('stowaway.v2').inspect(name)?.globalValue
}

const BADGES = { link: '🎟🔗', copy: '🎟↔', paused: '🎟Ⅱ' }
const LABELS = {
  copy: 'Independent copy',
  link: 'Shared link',
  paused: 'Paused link'
}
const STATUS = {
  clean: 'Up to date',
  modified: 'Unpublished changes',
  outdated: 'Newer shared copy available',
  conflict: 'Conflict',
  linked: 'Connected',
  broken: 'Broken link',
  paused: 'Local copy'
}
const COLORS = {
  outdated: 'stowaway.outdatedForeground',
  modified: 'stowaway.modifiedForeground',
  conflict: 'stowaway.conflictForeground',
  broken: 'stowaway.conflictForeground'
}

function decoration({ strategy, status, store }) {
  const tooltip = 'Stowaway · ' + LABELS[strategy] + ' · ' + STATUS[status] + ' · Store ' + store
  const mark = new FileDecoration(BADGES[strategy], tooltip, COLORS[status] && new ThemeColor(COLORS[status]))
  mark.propagate = false
  return mark
}

function activate(context) {
  const item = window.createStatusBarItem('stowaway', StatusBarAlignment.Left, 5)
  item.name = 'Stowaway'
  item.command = 'stowaway.status'
  let pending = Promise.resolve()
  let disposed = false

  const changed = new EventEmitter()
  let marks = new Map()
  let revision = 0
  const provider = {
    onDidChangeFileDecorations: changed.event,
    provideFileDecoration(uri) {
      if (workspace.isTrusted && !disposed) return marks.get(uri.toString())
    }
  }

  function clear() {
    revision++
    marks.clear()
    updateMenus([])
    changed.fire(undefined)
    item.hide()
  }

  async function update(opening, request) {
    const binary = binaryPath()
    if (disposed || request !== revision) return ''
    if (!workspace.isTrusted || !binary) {
      clear()
      if (workspace.isTrusted && setting('enabled') !== false) {
        item.command = 'stowaway.config'
        item.text = '$(stowaway-ticket) CLI unavailable'
        item.tooltip = 'Set the absolute path to the Stowaway executable in user settings.'
        item.backgroundColor = undefined
        item.show()
        return item.text
      }
      return ''
    }
    const next = new Map()
    const menuRows = []
    const totals = { modified: 0, conflicts: 0, unavailable: 0 }
    const folders = (workspace.workspaceFolders ?? []).filter(folder => folder.uri.scheme === 'file')
    for (const folder of folders) {
      if (disposed || request !== revision || binaryPath() !== binary || !workspace.isTrusted) return ''
      const enter = opening.some(entry => entry.uri.toString() === folder.uri.toString()) && setting('syncOnOpen') === true
      const prefix = folder.uri.path + '/'
      const nested = folders.filter(child => child.uri.path.startsWith(prefix))
        .map(child => child.uri.path.slice(prefix.length))
      const counts = await event(binary, folder.uri.fsPath, enter ? 'enter' : 'notify', nested)
      for (const name of Object.keys(totals)) totals[name] += counts[name]
      for (const row of counts.decorations) {
        const uri = Uri.joinPath(folder.uri, row.path)
        next.set(uri.toString(), decoration(row))
        menuRows.push([uri.toString(), row])
      }
    }
    if (disposed || !workspace.isTrusted || binaryPath() !== binary || request !== revision) return ''
    marks = next
    await updateMenus(menuRows)
    if (disposed || request !== revision) return ''
    changed.fire(undefined)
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
    item.command = 'stowaway.status'
    item.tooltip = 'Click to manage files. Run stowaway status and stowaway diff to inspect changes. For unavailable updates, check the CLI path and run stowaway doctor.'
    item.show()
    return item.text
  }

  function refresh(opening = []) {
    const request = revision
    // Serialize entry and manual refresh so each command sees its own complete result.
    pending = pending.then(() => update(opening, request))
    return pending
  }

  registerActions(context, refresh)
  context.subscriptions.push(
    { dispose() { disposed = true } },
    item, changed, window.registerFileDecorationProvider(provider),
    commands.registerCommand('stowaway.refresh', () => refresh()),
    workspace.onDidChangeWorkspaceFolders(change => {
      clear()
      refresh(change.added)
    }),
    workspace.onDidCreateFiles(() => refresh()),
    workspace.onDidDeleteFiles(() => refresh()),
    workspace.onDidRenameFiles(() => refresh()),
    workspace.onDidSaveTextDocument(doc => {
      if (workspace.getWorkspaceFolder(doc.uri)) refresh()
    }),
    workspace.onDidChangeConfiguration(change => {
      if (change.affectsConfiguration('stowaway.v2')) {
        clear()
        refresh()
      }
    }),
    window.onDidChangeWindowState(state => { if (state.focused) refresh() })
  )
  return refresh(workspace.workspaceFolders ?? []).then(() => provider)
}

module.exports = { activate }
