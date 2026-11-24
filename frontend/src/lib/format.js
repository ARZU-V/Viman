export function bytesToGB(bytes) {
  if (!bytes) return '0 GB'
  return (bytes / 1024 ** 3).toFixed(1) + ' GB'
}

export function percent(used, total) {
  if (!total) return 0
  return Math.round((used / total) * 100)
}