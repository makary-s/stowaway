const { realpath } = require('node:fs/promises')
const path = require('node:path')
const vscode = require('vscode')
const { commands, window, workspace, Uri } = vscode
const { run, configuration, storeFlag } = require('./cli')
const { comparisons } = require('./comparison')

const GUIDE = Uri.parse('https://github.com/makary-s/stowaway/blob/main/docs/installation.md')
const TICKET = '$(stowaway-ticket) '
const ACTIONS = {
  restore: 'Restore', link: 'Share', unlink: 'Drop from Working Copy', unlinkKeep: 'Drop and Keep Local Copy',
  compare: 'Compare with Shared Version', useLocal: 'Use Local Version', useShared: 'Use Shared Version',
  prune: 'Remove Broken Link', revealTarget: 'Reveal Target', importLocal: 'Share Target Contents'
}

function folders() {
  return (workspace.workspaceFolders ?? []).filter(f => f.uri.scheme === 'file')
}

function fullPath(cwd, relative) {
  const file = path.resolve(cwd, relative)
  const rel = path.relative(cwd, file)
  if (!rel || rel === '..' || rel.startsWith('../') || path.isAbsolute(relative)) {
    throw new Error('Choose a file or subfolder inside the workspace.')
  }
  return file
}

function missing(status) {
  return status.files.filter(f => f.actions.includes('restore'))
}

async function chooseFolder(uri) {
  if (uri) {
    if (uri.scheme !== 'file' || !workspace.getWorkspaceFolder(uri)) throw new Error('Choose a workspace folder.')
    return uri.fsPath
  }
  const roots = folders()
  if (!roots.length) throw new Error('Open a folder first.')
  const folder = roots.length === 1 ? roots[0] : await window.showWorkspaceFolderPick()
  return folder?.uri.fsPath
}

function activate(context) {
  if (!workspace.isTrusted) return
  const diff = comparisons(context)
  const states = new Map()
  const indexed = new Map()
  const decorations = new vscode.EventEmitter()
  const bar = window.createStatusBarItem(vscode.StatusBarAlignment.Left, 10)
  bar.command = 'stowaway.status'
  bar.name = 'Stowaway'

  function render() {
    indexed.clear()
    const summaries = []
    let issues = 0, linked = 0
    for (const [cwd, state] of states) {
      if (!state.status) continue
      const { files, store } = state.status
      const count = files.filter(f => f.needsAttention).length
      issues += count
      linked += files.filter(f => f.type === 'linked').length
      summaries.push(path.basename(cwd) + ' · ' + (store || 'Multiple stores') + '\n' +
        files.length + ' items · ' + missing(state.status).length + ' missing · ' + count + ' need attention')
      for (const file of files) indexed.set(fullPath(cwd, file.path), file)
    }
    const display = configuration().get('statusBar')
    if (summaries.length && (display === 'always' || (display === 'issues' && issues))) {
      bar.text = TICKET + (indexed.size ? linked : 'Stowaway') + (issues ? '  $(warning) ' + issues : '')
      bar.tooltip = summaries.join('\n\n') + '\n\nClick to manage shared files'
      bar.show()
    } else bar.hide()
    decorations.fire(undefined)
    const directories = []
    for (const [file, info] of indexed) {
      if (info.kind === 'directory') directories.push(Uri.file(file).toString())
    }
    commands.executeCommand('setContext', 'stowaway.directories', directories)
    for (const action of ['link', 'unlink', 'unlinkKeep', 'compare']) {
      const uris = []
      for (const [file, info] of indexed) {
        if (info.actions.includes(action)) uris.push(Uri.file(file).toString())
      }
      commands.executeCommand('setContext', 'stowaway.' + action, uris)
    }
  }

  async function report(error) {
    if (error.code === 'ENOENT' || error.code === 'unsupported') {
      const answer = await window.showErrorMessage('Stowaway: ' + error.message, 'Installation Guide', 'Select Executable')
      if (answer === 'Installation Guide') return vscode.env.openExternal(GUIDE)
      if (answer === 'Select Executable') {
        const selected = await window.showOpenDialog({ canSelectMany: false, title: 'Select Stowaway executable' })
        if (selected?.length) await configuration().update('executablePath', selected[0].fsPath, vscode.ConfigurationTarget.Global)
      }
      return
    }
    if (await window.showErrorMessage('Stowaway: ' + error.message, 'Refresh') === 'Refresh') await refresh()
  }

  function guarded(fn) {
    return (...args) => Promise.resolve().then(() => fn(...args)).catch(report)
  }

  // Events during a scan request one fresh scan after the current read.
  function scan(cwd) {
    const state = states.get(cwd)
    if (state.pending) {
      state.repeat = true
      return state.pending
    }
    state.pending = (async () => {
      do {
        state.repeat = false
        try {
          state.status = await run(cwd, ['status', '--json'])
          state.error = undefined
        } catch (error) {
          state.status = undefined
          state.error = error.code === 'outside_project' ? undefined : error
        }
      } while (state.repeat && states.get(cwd) === state)
      state.pending = undefined
    })()
    return state.pending
  }

  let previousError, notifying = false
  async function refresh(notify = false, manual = false) {
    const roots = new Set(folders().map(f => f.uri.fsPath))
    for (const cwd of states.keys()) if (!roots.has(cwd)) states.delete(cwd)
    for (const cwd of roots) if (!states.has(cwd)) states.set(cwd, {})
    await Promise.all([...roots].map(scan))
    render()
    const error = [...states.values()].find(s => s.error)?.error
    const changed = error?.message !== previousError
    previousError = error?.message
    if (error && (changed || manual)) return report(error)
    const offers = []
    for (const [cwd, state] of states) {
      if (!state.status) continue
      const files = missing(state.status)
      const key = JSON.stringify(files.map(file => [file.store, file.path]))
      if (!files.length) state.offered = undefined
      else if (notify && !notifying && key !== state.offered && configuration().get('notifications.missingFiles')) {
        offers.push({ cwd, files, store: state.status.store })
        state.offered = key
      }
    }
    if (!offers.length) return
    notifying = true
    try {
      const count = offers.reduce((n, o) => n + o.files.length, 0)
      const where = offers.length === 1 ? path.basename(offers[0].cwd) : offers.length + ' folders'
      const choice = await window.showInformationMessage(
        'Stowaway: ' + count + ' shared ' + (count === 1 ? 'item is' : 'items are') + ' missing in ' + where + '.',
        'Restore All', 'Show Missing', "Don't Show Again")
      if (choice === 'Restore All') await restore(offers)
      if (choice === 'Show Missing') await show(offers.map(o => o.cwd), true)
      if (choice === "Don't Show Again") {
        await configuration().update('notifications.missingFiles', false, vscode.ConfigurationTarget.Global)
      }
    } finally { notifying = false }
  }

  let timer, pendingNotification = false
  function schedule(notify = false) {
    pendingNotification ||= notify
    clearTimeout(timer)
    timer = setTimeout(guarded(() => {
      const notify = pendingNotification
      pendingNotification = false
      return refresh(notify)
    }), 350)
  }

  function ensureClean(cwd, files) {
    if (!workspace.getWorkspaceFolder(Uri.file(cwd))) throw new Error('Open this folder again to continue.')
    const paths = new Set()
    const directories = []
    for (const file of files) {
      const local = fullPath(cwd, file.path)
      const entries = [local]
      if (file.target) entries.push(path.resolve(path.dirname(local), file.target))
      for (const entry of entries) {
        paths.add(entry)
        if (file.kind === 'directory') directories.push(entry + path.sep)
      }
    }
    for (const doc of workspace.textDocuments) {
      if (!doc.isDirty || doc.uri.scheme !== 'file') continue
      if (paths.has(doc.uri.fsPath) || directories.some(prefix => doc.uri.fsPath.startsWith(prefix))) {
        throw new Error('Save or revert changes in ' + doc.fileName + ' first.')
      }
    }
  }

  async function change(operations) {
    let count = 0
    const failures = []
    try {
      for (const { cwd, files, args, store } of operations) {
        if (!files.length) continue
        try {
          ensureClean(cwd, files)
          const res = await run(cwd, [...args, '--json', ...storeFlag(store), '--', ...files.map(f => f.path)])
          for (const item of res.results) {
            if (item.result === 'changed') count++
            if (item.result === 'failed') failures.push(item.path + ': ' + item.error.message)
          }
        } catch (error) { failures.push(error.message) }
      }
    } finally { await refresh() }
    if (failures.length) {
      const summary = count ? count + ' changed. ' : ''
      const rest = failures.length > 1 ? ' (+' + (failures.length - 1) + ' more issues)' : ''
      if (await window.showWarningMessage('Stowaway: ' + summary + failures[0] + rest, 'Show Status') === 'Show Status') {
        await show(operations.map(o => o.cwd))
      }
    }
  }

  function restore(offers) {
    return change(offers.map(o => ({ ...o, args: ['--restore-only', '--literal'] })))
  }

  async function show(roots, onlyMissing = false) {
    const offers = [], entries = []
    for (const cwd of roots) {
      const status = await read(cwd)
      const files = missing(status)
      if (files.length) offers.push({ cwd, files, store: status.store })
      for (const file of onlyMissing ? files : status.files) {
        const group = file.needsAttention ? 'Need Attention' : file.type === 'linked' ? 'Linked' : 'Local'
        const directory = path.dirname(file.path)
        const location = directory === '.' ? '' : directory
        const description = roots.length > 1 ? path.join(path.basename(cwd), location) : location
        entries.push({
          cwd, file, group, description,
          label: (file.needsAttention ? '$(warning) ' : file.type === 'linked' ? TICKET : '') +
            path.basename(file.path) + (file.kind === 'directory' ? '/' : ''),
          detail: file.error?.message || (file.target ? file.type + ' → ' + file.target : file.type)
        })
      }
    }
    const items = []
    if (offers.length) items.push({ label: '$(cloud-download) Restore All Missing Items', restore: true })
    for (const group of ['Need Attention', 'Local', 'Linked']) {
      const files = entries.filter(entry => entry.group === group)
      if (files.length) items.push({ label: group, kind: vscode.QuickPickItemKind.Separator }, ...files)
    }
    if (!items.length) return window.showInformationMessage(onlyMissing ? 'Stowaway: No missing items.' :
      'Stowaway: Nothing shared here. Right-click an ignored file or folder and select Stowaway → Manage File or Folder.')
    const selected = await window.showQuickPick(items, {
      title: 'Stowaway · ' + (roots.length === 1 ? path.basename(roots[0]) : 'Workspace'),
      matchOnDescription: true, placeHolder: 'Find a file or folder by name or path'
    })
    if (selected?.restore) return restore(offers)
    if (selected) return manage(Uri.file(fullPath(selected.cwd, selected.file.path)), undefined, selected.cwd)
  }

  async function read(cwd) {
    if (!states.has(cwd)) return run(cwd, ['status', '--json'])
    const state = states.get(cwd)
    await scan(cwd)
    render()
    if (state.error) throw state.error
    if (!state.status) throw new Error('No project found. Choose a working copy.')
    return state.status
  }

  async function manage(uri, action, cwd) {
    uri ??= window.activeTextEditor?.document.uri
    if (!uri || uri.scheme !== 'file') {
      const chosen = await window.showOpenDialog({
        title: 'Select a file or folder in your working copy', canSelectMany: false,
        canSelectFiles: true, canSelectFolders: true
      })
      if (!chosen?.length) return
      uri = chosen[0]
    }
    cwd ??= workspace.getWorkspaceFolder(uri)?.uri.fsPath
    if (!cwd) throw new Error('Choose a file inside the working folder.')
    const relative = path.relative(cwd, uri.fsPath)
    fullPath(cwd, relative)
    const result = await run(cwd, ['status', '--json', '--literal', '--', relative])
    const file = result.files.find(f => f.path === relative)
    if (!file) throw new Error('Path no longer available. Refresh to check the folder.')
    const directory = file.kind === 'directory'
    if (file.trackedBy && !file.actions.length) {
      const reason = directory ? 'Folder or contents tracked by ' : 'Tracked by '
      return window.showInformationMessage('Stowaway: ' + relative + ' · ' + reason + file.trackedBy)
    }
    file.store ||= result.store
    if (!action) {
      const items = file.actions.filter(a => ACTIONS[a] && !['useLocal', 'useShared'].includes(a))
        .map(a => ({ label: ACTIONS[a], action: a }))
      if (file.type === 'linked') items.unshift({ label: directory ? 'Reveal Folder in Explorer' : 'Open File', action: 'open' })
      if (file.error) items.push({ label: 'Retry', action: 'retry' })
      const detail = file.error?.message || (file.target ? 'Target: ' + file.target :
        !result.store ? 'Several stores are in use. Open a subfolder using one store.' :
        !file.ignored ? 'Check the ignore rules or use stowaway --force with an exact path in the terminal.' :
        file.type + ' · ' + file.store)
      if (!items.length) return window.showInformationMessage('Stowaway: ' + relative + ' · ' + detail)
      action = (await window.showQuickPick(items, { title: relative, placeHolder: detail }))?.action
      if (!action) return
      if (action === 'open') return directory ? commands.executeCommand('revealInExplorer', uri) : window.showTextDocument(uri)
      if (action === 'retry') return manage(uri, undefined, cwd)
    }
    if (!file.actions.includes(action)) throw new Error(ACTIONS[action] + ' is unavailable for ' + relative + '. Choose Manage File or Folder.')
    if (action === 'revealTarget') {
      // Keep '..' until the filesystem resolves intermediate links. The leaf may be missing.
      const raw = path.isAbsolute(file.target) ? file.target : path.dirname(uri.fsPath) + path.sep + file.target
      const target = Uri.file(raw.split(path.sep).includes('..')
        ? path.join(await realpath(path.dirname(raw)), path.basename(raw))
        : path.normalize(raw))
      return commands.executeCommand(workspace.getWorkspaceFolder(target) ? 'revealInExplorer' : 'revealFileInOS', target)
    }
    if (action === 'compare') {
      ensureClean(cwd, [file])
      return diff.open(cwd, file, result.project)
    }
    if (action === 'restore') return restore([{ cwd, files: [file], store: file.store }])

    const args = {
      link: ['--literal', '--expect', 'absent'],
      importLocal: ['--literal', '--use-local', '--expect', file.importVersion],
      prune: ['--literal', '--prune'],
      unlink: ['drop'],
      unlinkKeep: ['drop', '--keep']
    }[action]
    if (!args) return
    const question = {
      importLocal: 'Share the contents of ' + file.target + ' in ' + file.store + '?',
      prune: 'Remove the broken Stowaway link ' + relative + '?',
      unlink: 'Remove ' + relative + ' from this working copy? The shared version stays in storage.'
    }[action]
    if (question && !await window.showWarningMessage(question, { modal: true }, ACTIONS[action])) return
    if (action === 'importLocal') {
      if (!await confirmRedirect(file)) return
      args.push('--replace-symlinks')
    }
    return change([{ cwd, files: [file], args, store: file.store }])
  }

  async function confirmRedirect(file) {
    const choice = await window.showWarningMessage('Replace the external link at ' + file.path + '?', {
      modal: true,
      detail: 'Another tool may manage this link. Its target stays at ' + file.target +
        '. This working copy will use the Stowaway link instead.'
    }, 'Replace External Link')
    return choice === 'Replace External Link'
  }

  async function replace(action) {
    const version = diff.active()
    if (!version) throw new Error('Open a current Stowaway comparison first.')
    if (!version.actions.includes(action)) {
      window.showWarningMessage('Stowaway: This comparison is read-only. See the folder summary for details.')
      return
    }
    const { cwd, file, token, project, localMode, sharedMode } = version
    const local = action === 'useLocal'
    const question = local ? 'Replace the shared version of ' + file.path + '? This updates every linked working copy.'
      : 'Replace ' + file.path + '? ' + (file.target ? 'The external target stays in place.' : 'Your local changes will be lost.')
    ensureClean(cwd, [file])
    const options = { modal: true }
    if (file.kind === 'directory') {
      options.detail = 'This replaces the entire folder. Contents are not merged.'
    } else if (localMode !== sharedMode) {
      options.detail = local
        ? `Shared file permissions will change from ${sharedMode} to ${localMode}.`
        : `This working copy will use the shared file permissions (${sharedMode}) instead of ${localMode}.`
    }
    if (!await window.showWarningMessage(question, options, ACTIONS[action])) return
    if (file.target && !await confirmRedirect(file)) return
    // A different open worktree may have unsaved edits to this shared file.
    if (local) {
      const key = path.join(project.scope, file.path)
      for (const [root, state] of states) {
        const status = state.status
        if (status?.project.id !== project.id) continue
        const linked = status.files.filter(f => f.type === 'linked' && f.store === file.store &&
          path.join(status.project.scope, f.path) === key)
        ensureClean(root, linked)
      }
    }
    const args = ['--literal', local ? '--use-local' : '--use-shared', '--expect', token]
    if (file.target) args.push('--replace-symlinks')
    return change([{ cwd, files: [file], args, store: file.store }])
  }

  function register(name, fn) {
    context.subscriptions.push(commands.registerCommand('stowaway.' + name, guarded(fn)))
  }

  register('status', async uri => {
    const cwd = await chooseFolder(uri)
    if (cwd) await show([cwd])
  })
  register('restore', async uri => {
    const cwd = await chooseFolder(uri)
    if (!cwd) return
    const status = await read(cwd)
    if (!status.store) throw new Error('Several stores are in use. Choose a subfolder using one store.')
    const files = missing(status)
    if (!files.length) return window.showInformationMessage('Stowaway: Nothing to restore here.')
    await restore([{ cwd, files, store: status.store }])
  })
  register('manage', uri => manage(uri))
  for (const action of ['link', 'unlink', 'unlinkKeep', 'compare']) register(action, uri => manage(uri, action))
  for (const action of ['useLocal', 'useShared']) register(action, () => replace(action))
  register('refresh', () => refresh(false, true))
  register('config', async () => {
    const config = await run(undefined, ['config', '--path'])
    const uri = Uri.file(config)
    try {
      await workspace.fs.stat(uri)
    } catch (error) {
      if (error.code !== 'FileNotFound') throw error
      return window.showInformationMessage('Stowaway: No config yet. Share an ignored file to create ' + config + '.')
    }
    await window.showTextDocument(uri)
  })

  let lastFocus = 0
  context.subscriptions.push(
    bar, decorations,
    window.registerFileDecorationProvider({
      onDidChangeFileDecorations: decorations.event,
      provideFileDecoration(uri) {
        if (uri.scheme !== 'file' || !configuration().get('fileDecorations')) return
        const file = indexed.get(uri.fsPath)
        if (file?.needsAttention) return new vscode.FileDecoration('!', 'Stowaway: Needs attention', new vscode.ThemeColor('list.warningForeground'))
        // The stable FileDecoration API only accepts text badges.
        if (file?.type === 'linked') return new vscode.FileDecoration('🎟', 'Stowaway: Linked to ' + file.store)
      }
    }),
    workspace.onDidChangeWorkspaceFolders(() => schedule(true)),
    workspace.onDidCreateFiles(() => schedule()),
    workspace.onDidDeleteFiles(() => schedule()),
    workspace.onDidRenameFiles(() => schedule()),
    window.onDidChangeWindowState(({ focused }) => {
      if (focused && Date.now() - lastFocus > 5000) {
        lastFocus = Date.now()
        schedule(true)
      }
    }),
    workspace.onDidChangeConfiguration(event => {
      if (event.affectsConfiguration('stowaway')) schedule(true)
    }),
    { dispose: () => { clearTimeout(timer); states.clear() } }
  )
  guarded(refresh)(true)
}

module.exports = { activate }
