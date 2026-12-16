const { createHash, randomUUID } = require('node:crypto')
const { readFile } = require('node:fs/promises')
const path = require('node:path')
const { Uri, TabInputText, TabInputTextDiff, commands, window, workspace } = require('vscode')
const { run, storeFlag } = require('./cli')

const SCHEME = 'stowaway-shared'
const FILE_MODE = /^0[0-7]{3}$/

function text(buffer) {
  if (buffer.includes(0)) throw new Error('Only text files can be compared.')
  try {
    return new TextDecoder('utf-8', { fatal: true }).decode(buffer)
  } catch {
    throw new Error('Only UTF-8 files can be compared.')
  }
}

function comparisons(context) {
  const versions = new Map()
  function active() {
    const input = window.tabGroups.activeTabGroup.activeTab?.input
    if (input instanceof TabInputText) {
      const version = versions.get(input.uri.toString())
      if (version?.file.kind === 'directory') return version
    }
    if (!(input instanceof TabInputTextDiff)) return
    const version = versions.get(input.original.toString())
    if (version && input.modified.fsPath === version.local.fsPath) return version
  }

  function update() {
    const actions = active()?.actions ?? []
    commands.executeCommand('setContext', 'stowaway.canUseLocal', actions.includes('useLocal'))
    commands.executeCommand('setContext', 'stowaway.canUseShared', actions.includes('useShared'))
  }

  context.subscriptions.push(
    workspace.registerTextDocumentContentProvider(SCHEME, {
      provideTextDocumentContent(uri) {
        const version = versions.get(uri.toString())
        if (!version) throw new Error('Comparison expired. Compare again.')
        return version.content
      }
    }),
    workspace.onDidCloseTextDocument(doc => {
      if (doc.uri.scheme === SCHEME) versions.delete(doc.uri.toString())
    }),
    window.tabGroups.onDidChangeTabs(update),
    window.tabGroups.onDidChangeTabGroups(update),
    window.onDidChangeActiveTextEditor(update)
  )

  async function compare(cwd, file, local) {
    if (file.kind === 'directory') {
      const data = await run(cwd, ['diff', '--json', '--literal', ...storeFlag(file.store), '--', file.path])
      if (!data.version || typeof data.summary !== 'string' || typeof data.sharedHasSymlinks !== 'boolean') {
        throw new Error('Invalid folder comparison. Check the Stowaway CLI.')
      }
      if (data.target !== file.target) throw new Error('The external link changed. Compare the folder again.')
      // Redirecting the outer link requires --replace-symlinks, which also
      // permits discarding links inside the shared folder.
      if (data.sharedHasSymlinks) {
        const reason = 'The shared folder contains symbolic links. Move them out of the folder and compare again to choose a version.'
        return { actions: [], content: reason + '\n\n' + data.summary }
      }
      return { actions: file.actions, token: data.version, content: data.summary }
    }
    const data = await run(cwd, ['show', '--shared', '--json', ...storeFlag(file.store), '--', file.path])
    if (data.target !== file.target) throw new Error('The external link changed. Compare the file again.')
    const buffer = await readFile(local.fsPath)
    const doc = await workspace.openTextDocument(local)
    if (!data.version || data.localHash !== createHash('sha256').update(buffer).digest('hex') ||
        doc.isDirty || doc.getText() !== text(buffer)) {
      throw new Error('Save or reload the local file, then compare again.')
    }
    if (!FILE_MODE.test(data.localMode) || !FILE_MODE.test(data.sharedMode)) {
      throw new Error('Invalid file permissions in comparison. Check the Stowaway CLI.')
    }
    return {
      actions: file.actions, token: data.version, content: text(Buffer.from(data.content, 'base64')),
      localMode: data.localMode, sharedMode: data.sharedMode
    }
  }

  async function open(cwd, file, project) {
    const local = Uri.file(path.join(cwd, file.path))
    const data = await compare(cwd, file, local)
    // Only the random ID and file name appear in VS Code history.
    const name = path.basename(file.path) + (file.kind === 'directory' ? '.diff' : '')
    const shared = Uri.from({ scheme: SCHEME, path: '/' + randomUUID() + '/' + name })
    versions.set(shared.toString(), { cwd, local, file, project, ...data })
    try {
      if (file.kind === 'directory') {
        await window.showTextDocument(await workspace.openTextDocument(shared))
      } else {
        const title = name + ' · Shared (' + file.store + ') ↔ ' + (file.target || 'Local')
        await commands.executeCommand('vscode.diff', shared, local, title)
      }
      update()
    } catch (error) {
      versions.delete(shared.toString())
      throw error
    }
  }

  return { active, open }
}

module.exports = { comparisons }
