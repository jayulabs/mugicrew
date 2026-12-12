// Picks the Critique section 7 quotes from `bd list --label kind:critique --all --json`:
// the earliest-created blocking one, never the "Nits and smells…" aggregate a Review files beside it.
const isNits = (c) => /^nits and smells/i.test((c.title ?? '').trim());

export function pickCritique(list) {
  const blocking = list.filter((c) => !isNits(c));
  blocking.sort((a, b) => String(a.created_at ?? '').localeCompare(String(b.created_at ?? '')));
  return blocking[0];
}
