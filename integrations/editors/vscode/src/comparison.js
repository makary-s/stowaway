const { randomUUID } = require('node:crypto')
const { commands, Uri, window, workspace } = require('vscode')

const SCHEME = 'stowaway-comparison'

function canChoose(row, side) {
  if (!row?.token || !['local', 'shared'].includes(side)) return false
  if (row.status === 'paused') return row.live === true
  if (row.live) return side === 'shared' && ['modified', 'outdated', 'conflict', 'private'].includes(row.status)
  if (row.status === 'private') return side === 'shared'
  return ['modified', 'outdated', 'conflict'].includes(row.status)
}

function comparisons(context, choose) {
  // Document URIs contain only a random session ID and fixed labels. Neither
  // version is written to a temp file or embedded in restorable editor state.
  const documents = new Map()
  function active() {
    const input = window.tabGroups.activeTabGroup.activeTab?.input
    const doc = documents.get((input?.modified ?? input?.uri)?.toString())
    if (!doc?.row || !workspace.isTrusted) return
    if (doc.row.directory ? input.uri : input.original?.toString() === doc.original) return doc
  }

  async function update() {
    const row = active()?.row
    await Promise.all([
      commands.executeCommand('setContext', 'stowaway.canUseLocal', canChoose(row, 'local')),
      commands.executeCommand('setContext', 'stowaway.canUseShared', canChoose(row, 'shared'))
    ])
  }

  async function select(side) {
    const doc = active()
    if (!canChoose(doc?.row, side)) {
      window.showWarningMessage('Open a Stowaway comparison with a selectable version first.')
      return
    }
    try {
      return await choose(doc.uri, doc.row, side)
    } catch {
      window.showErrorMessage('Stowaway could not apply this version. Compare again to check for changes.')
    }
  }

  context.subscriptions.push(
    workspace.registerTextDocumentContentProvider(SCHEME, {
      provideTextDocumentContent(uri) {
        return documents.get(uri.toString())?.text ?? ''
      }
    }),
    workspace.onDidCloseTextDocument(doc => {
      if (documents.delete(doc.uri.toString())) update()
    }),
    window.tabGroups.onDidChangeTabs(update),
    window.tabGroups.onDidChangeTabGroups(update),
    commands.registerCommand('stowaway.useLocal', () => select('local')),
    commands.registerCommand('stowaway.useShared', () => select('shared')),
    { dispose() { documents.clear() } }
  )

  return async (uri, row) => {
    if (!workspace.isTrusted) return
    const { relative, store, token, status, live, directory, sharedText, localText, diff } = row
    if (!directory && (typeof sharedText !== 'string' || typeof localText !== 'string')) {
      const choices = ['local', 'shared'].filter(side => canChoose(row, side))
        .map(side => ({ label: side === 'local' ? 'Use Local Version…' : 'Use Shared Version…', side }))
      if (!choices.length || !row.different) {
        void window.showInformationMessage('No text comparison available for this binary file.')
        return
      }
      const choice = await window.showQuickPick(choices, {
        title: relative + ' · Binary versions differ', placeHolder: 'No text preview available. Choose a version or cancel.'
      })
      if (choice) return choose(uri, row, choice.side)
      return
    }
    const { sharedMode, localMode } = row
    const modes = /^0[0-7]{3}$/.test(sharedMode) && /^0[0-7]{3}$/.test(localMode) && sharedMode !== localMode
    if (directory && !diff) {
      window.showInformationMessage('Stowaway found no tree changes.')
      return
    }
    if (!directory && sharedText === localText && !modes) {
      window.showInformationMessage('The text is identical. Check file permissions and whether both files exist.')
      if (!canChoose(row, 'shared')) return
    }
    const id = randomUUID()
    const resource = name => Uri.from({ scheme: SCHEME, path: '/' + id + '/' + name })
    const left = resource('Shared.txt')
    const right = resource(directory ? 'Changes.diff' : 'Local.txt')
    const metadata = { relative, store, token, status, live, directory }
    documents.set(right.toString(), { uri, row: metadata, original: left.toString(), text: directory ? diff : localText })
    try {
      if (directory) {
        await window.showTextDocument(await workspace.openTextDocument(right), { preview: true })
      } else {
        documents.set(left.toString(), { text: sharedText })
        const labels = modes
          ? 'Shared ' + sharedMode + ' ↔ Local ' + localMode
          : 'Shared ↔ Local'
        await commands.executeCommand('vscode.diff', left, right, relative + ' · ' + labels, { preview: true })
      }
      await update()
    } catch {
      documents.delete(left.toString())
      documents.delete(right.toString())
      window.showErrorMessage('Stowaway could not open the comparison.')
    }
  }
}

module.exports = { comparisons, canChoose }
