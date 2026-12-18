const path = require('node:path')
const { commands, Uri, window, workspace } = require('vscode')
const { binaryPath } = require('./discovery')
const { comparisons, canChoose } = require('./comparison')
const { report } = require('./cli')

const ACTIONS = {
  add: ['Add', 'Save the entire item in the shared store. It may contain secrets.'],
  compare: ['Compare with Shared Version'],
  push: ['Push', 'Publish the full local version and try delivery to other working copies.'],
  pull: ['Pull'],
  restore: ['Restore Shared Version', 'Discard local changes and replace this item with the shared version.'],
  on: ['Enable Live Link', 'Edits will immediately affect every connected link.'],
  off: ['Disable Live Link', 'Switch to independent copies for everyone. Unavailable worktrees may be left with broken links.'],
  pause: ['Pause Link'],
  resume: ['Resume Link', 'End the pause here. If live sharing ended, your local edits stay local.'],
  forget: ['Forget', 'Delete the shared version for everyone. Keep the local item. Other links may break.']
}

function available(row) {
  if (row.error) return []
  switch (row.status) {
    case 'unmanaged': return ['add']
    case 'clean': return row.live ? ['pull'] : ['push', 'on', 'forget']
    case 'modified': return row.live ? ['compare', 'restore'] : ['compare', 'push', 'restore']
    case 'outdated': return ['compare', 'pull']
    case 'conflict':
    case 'private': return ['compare', 'restore']
    case 'missing':
    case 'broken': return ['pull']
    case 'linked': return ['pause', 'off', 'forget']
    case 'paused': return ['compare', 'resume']
    default: return []
  }
}

function updateMenus(rows) {
  const keys = { managed: [] }
  for (const id of Object.keys(ACTIONS)) keys[id] = []
  for (const [uri, row] of rows) {
    keys.managed.push(uri)
    for (const id of available(row)) keys[id].push(uri)
  }
  return Promise.all(Object.entries(keys).map(([id, uris]) =>
    commands.executeCommand('setContext', 'stowaway.' + id, uris)))
}

function target(uri) {
  const folder = uri?.scheme === 'file' && workspace.getWorkspaceFolder(uri)
  if (!folder || !workspace.isTrusted) return
  const cwd = folder.uri.fsPath
  const name = path.relative(cwd, uri.fsPath)
  if (path.isAbsolute(name) || name.split(path.sep).includes('..')) return
  return { cwd, name }
}

function dirty(uri) {
  return workspace.textDocuments.some(doc => doc.isDirty && doc.uri.scheme === 'file' &&
    (doc.uri.fsPath === uri.fsPath || doc.uri.fsPath.startsWith(uri.fsPath + path.sep)))
}

async function inspect(binary, uri, verb) {
  const selected = target(uri)
  if (!selected?.name || binaryPath() !== binary) return
  const { rows } = await report(binary, selected.cwd, [verb, '--editor', '--literal', '--', selected.name])
  if (rows.length === 1 && rows[0].relative === selected.name && !rows[0].error) return rows[0]
}

function settings() {
  return commands.executeCommand('workbench.action.openSettings', '@ext:makary-s.stowaway')
}

function registerActions(context, refresh) {
  async function guarded(fn) {
    if (!workspace.isTrusted) return
    const binary = binaryPath()
    if (!binary) {
      if (await window.showWarningMessage('Enable Stowaway and select a trusted CLI in user settings.', 'Open Settings')) await settings()
      return
    }
    try {
      return await fn(binary)
    } catch (error) {
      if (error.message === 'stale') {
        void window.showWarningMessage('This item changed since review. Compare the current versions before choosing again.')
      } else {
        void window.showErrorMessage('Stowaway could not complete the command. Check the current status and your CLI version before retrying.')
      }
    }
  }

  const compare = comparisons(context, (uri, row, side) => guarded(async binary => {
    if (canChoose(row, side)) return apply(binary, uri, row, row.status === 'paused' ? 'resume' : side === 'local' ? 'push' : 'restore', side)
  }))

  async function apply(binary, uri, row, id, side) {
    const selected = target(uri)
    if (!selected?.name || row.relative !== selected.name || !row.token) throw new Error()
    if (dirty(uri)) {
      void window.showWarningMessage('Save or revert unsaved changes in this item first.')
      return
    }
    if (id === 'compare') {
      const snapshot = await inspect(binary, uri, 'diff')
      if (!snapshot || snapshot.token !== row.token) throw new Error()
      return compare(uri, snapshot)
    }

    const [label, warning] = ACTIONS[id]
    const action = side === 'local' ? 'Use Local Version' : side === 'shared' ? 'Use Shared Version' : label
    const detail = row.live && id === 'restore' ? 'Discard this copy and reconnect to the live version. Future edits will be shared immediately.'
      : side === 'local' ? 'Replace the shared version for everyone with your full local version.'
      : side === 'shared' ? 'Discard your local version and use the shared version.' : warning
    if (id === 'resume' && !side && row.live) {
      const snapshot = await inspect(binary, uri, 'diff')
      if (!snapshot || snapshot.token !== row.token) throw new Error()
      if (snapshot.different) return compare(uri, snapshot)
    }
    if (detail && await window.showWarningMessage(action + ' · ' + row.relative + '  (' + row.store + ')',
      { modal: true, detail }, action) !== action) return
    if (binary !== binaryPath() || target(uri)?.cwd !== selected.cwd || dirty(uri)) throw new Error()

    const args = ['on', 'off', 'pause', 'resume'].includes(id) ? ['link', id] : [id]
    if (id === 'off') args.push('--yes')
    if (side && id !== 'restore') args.push('--use-' + side)
    args.push('--expect=' + row.token)
    args.push('--literal', '--', selected.name)
    try {
      const { rows, deliveries } = await report(binary, selected.cwd, args)
      if (rows.length !== 1 || rows[0].error || rows[0].action === 'skip') throw new Error()
      const failed = deliveries.filter(result => result.error).length
      const skipped = deliveries.filter(result => !result.error && result.action === 'skip').length
      const message = 'Stowaway · ' + action + ' completed here.'
      if (failed || skipped) {
        void window.showWarningMessage(message + ' Delivery or registration issues: ' + failed + '. Skipped: ' + skipped + '.')
      } else {
        window.setStatusBarMessage('$(check) ' + message, 4000)
      }
      return true
    } finally {
      await refresh()
    }
  }

  async function run(binary, id, uri) {
    if (!uri && id === 'add') {
      const picked = await window.showOpenDialog({ canSelectFiles: true, canSelectFolders: true, canSelectMany: false, title: 'Add an ignored file or folder' })
      uri = picked?.[0]
      if (!uri) return
    }
    if (!uri && id === 'manage' && target(window.activeTextEditor?.document.uri)) uri = window.activeTextEditor.document.uri
    if (!uri || uri.scheme !== 'file') {
      const folders = (workspace.workspaceFolders ?? []).filter(f => f.uri.scheme === 'file')
      uri = (folders.length === 1 ? folders[0] : await window.showWorkspaceFolderPick())?.uri
      if (!uri) return
    }
    const selected = target(uri)
    if (!selected) throw new Error()
    let row
    if (selected.name && !['status', 'missing'].includes(id)) {
      row = await inspect(binary, uri, 'status')
      if (!row) {
        void window.showWarningMessage('Stowaway cannot manage this selection. Check that it is ignored, untracked and outside other managed folders.')
        return
      }
    } else {
      const { rows } = await report(binary, selected.cwd, ['status', '--editor'])
      const choices = []
      for (const item of rows) {
        const name = item.relative
        if (!name || path.isAbsolute(name) || name.split('/').some(part => !part || part === '.' || part === '..')) continue
        if (selected.name && name !== selected.name && !name.startsWith(selected.name + '/')) continue
        if (id === 'missing' ? item.status !== 'missing' : !['manage', 'status'].includes(id) && !available(item).includes(id)) continue
        choices.push({ label: name, description: item.status + ' · ' + item.store, row: item })
      }
      if (!choices.length) {
        void window.showInformationMessage(id === 'missing' ? 'No missing Stowaway items here.' : 'No matching Stowaway items here.')
        return
      }
      const choice = await window.showQuickPick(choices, { title: id === 'missing' ? 'Restore a missing item' : 'Stowaway · ' + selected.cwd,
        placeHolder: 'Choose a file or folder to manage' })
      if (!choice) return
      uri = Uri.file(path.join(selected.cwd, choice.row.relative))
      row = await inspect(binary, uri, 'status')
      if (!row || row.token !== choice.row.token) throw new Error()
      if (id === 'missing') id = 'pull'
    }
    const ids = available(row)
    if (!ids.length) {
      void window.showWarningMessage('No safe action here. Inspect stowaway doctor for this path.')
      return
    }
    if (id === 'manage' || id === 'status' || !ids.includes(id)) {
      const choice = await window.showQuickPick(ids.map(key => ({ label: ACTIONS[key][0], id: key })), {
        title: row.relative + ' · ' + row.status + ' · ' + row.store
      })
      if (!choice) return
      id = choice.id
    }
    return apply(binary, uri, row, id)
  }

  context.subscriptions.push(commands.registerCommand('stowaway.config', settings))
  for (const id of ['status', 'manage', 'missing', ...Object.keys(ACTIONS)]) {
    context.subscriptions.push(commands.registerCommand('stowaway.' + id, uri => guarded(binary => run(binary, id, uri))))
  }
}

module.exports = { registerActions, updateMenus }
