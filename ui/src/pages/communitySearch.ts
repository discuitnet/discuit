import type { Community } from '../serverTypes';

export function matchesCommunitySearch(
  community: Pick<Community, 'name' | 'about'>,
  query: string
) {
  const term = query.trim().toLowerCase();
  return (
    term === '' ||
    community.name.toLowerCase().includes(term) ||
    (community.about ?? '').toLowerCase().includes(term)
  );
}
