// tail shortens a path to max characters from its start, so the file
// name stays: Assets/Game/Scripts/Runtime/Game.sln becomes
// …/Scripts/Runtime/Game.sln. For text no style can cut, a select's options.
export function tail(path: string, max = 40): string {
  if (path.length <= max) return path
  const cut = path.slice(path.length - max + 1)
  const at = cut.search(/[\\/]/)
  return '…' + (at >= 0 && at < cut.length - 1 ? cut.slice(at) : cut)
}

// shortName shortens an assembly name to max characters by dropping its
// leading parts, as the end tells assemblies apart:
// Rapsodo.Golf.Gameplay.Runtime becomes …Gameplay.Runtime.
export function shortName(name: string, max: number): string {
  if (name.length <= max) return name
  const parts = name.split('.')
  while (parts.length > 1 && parts.join('.').length + 1 > max) parts.shift()
  const rest = parts.join('.')
  return rest.length + 1 <= max ? '…' + rest : '…' + name.slice(name.length - max + 1)
}
