const { createHash, randomUUID } = require('node:crypto')
const { readFile } = require('node:fs/promises')
const path = require('node:path')
const { Uri, TabInputTextDiff, commands, window, workspace } = require('vscode')
const { run, storeFlag } = require('./cli')

const SCHEME = 'stowaway-shared'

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
    if (!(input instanceof TabInputTextDiff)) return
    const version = versions.get(input.original.toString())
    if (version && input.modified.fsPath === version.local.fsPath) return version
  }

  function update() {
    const actions = active()?.file.actions ?? []
    commands.executeCommand('setContext', 'stowaway.canUseLocal', actions.includes('useLocal'))
    commands.executeCommand('setContext', 'stowaway.canUseShared', actions.includes('useShared'))
  }

  context.subscriptions.push(
    workspace.registerTextDocumentContentProvider(SCHEME, {
      provideTextDocumentContent(uri) {
        const version = versions.get(uri.toString())
        if (!version) throw new Error('Comparison expired. Compare this file again.')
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

  async function open(cwd, file, project) {
    const local = Uri.file(path.join(cwd, file.path))
    const data = await run(cwd, ['show', '--shared', '--json', ...storeFlag(file.store), '--', file.path])
    const buffer = await readFile(local.fsPath)
    const doc = await workspace.openTextDocument(local)
    if (!data.version || data.localHash !== createHash('sha256').update(buffer).digest('hex') ||
        doc.isDirty || doc.getText() !== text(buffer)) {
      throw new Error('Save or reload the local file, then compare again.')
    }

    // Only the random ID and file name appear in VS Code history.
    const name = path.basename(file.path)
    const shared = Uri.from({ scheme: SCHEME, path: '/' + randomUUID() + '/' + name })
    const version = { cwd, local, file, project, token: data.version, content: text(Buffer.from(data.content, 'base64')) }
    versions.set(shared.toString(), version)
    const title = name + ' · Shared (' + file.store + ') ↔ ' + (file.target || 'Local')
    try {
      await commands.executeCommand('vscode.diff', shared, local, title)
      update()
    } catch (error) {
      versions.delete(shared.toString())
      throw error
    }
  }

  return { active, open }
}

module.exports = { comparisons }
