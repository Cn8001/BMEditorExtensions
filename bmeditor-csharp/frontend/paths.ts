// tail shortens a path to max characters from its start, so the file
// name stays: Assets/Game/Scripts/Runtime/Game.sln becomes
// …/Scripts/Runtime/Game.sln. For text no style can cut, a select's options.
export function tail(path: string, max = 40): string {
  if (path.length <= max) return path
  const cut = path.slice(path.length - max + 1)
  const at = cut.search(/[\\/]/)
  return '…' + (at >= 0 && at < cut.length - 1 ? cut.slice(at) : cut)
}
