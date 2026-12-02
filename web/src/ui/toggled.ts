export function toggled<Item>(selected: ReadonlySet<Item>, item: Item): ReadonlySet<Item> {
  const next = new Set(selected)
  if (next.has(item)) next.delete(item)
  else next.add(item)
  return next
}
