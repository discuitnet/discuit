import assert from 'node:assert/strict';
import test from 'node:test';
import { matchesCommunitySearch } from '../src/pages/communitySearch.ts';

const plants = { name: 'Plants', about: 'Growing orchids indoors' };
const orchids = { name: 'Orchids', about: null };

test('a description-only match keeps its position ahead of a name match', () => {
  const results = [plants, orchids].filter((c) => matchesCommunitySearch(c, '  ORCHID  '));
  assert.deepEqual(results, [plants, orchids]);
});

test('a missing description still allows name matches and empty searches', () => {
  assert.equal(matchesCommunitySearch(orchids, 'chid'), true);
  assert.equal(matchesCommunitySearch(orchids, '  '), true);
  assert.equal(matchesCommunitySearch(orchids, 'indoors'), false);
});

test('only the public name and description are searched', () => {
  const community = { ...plants, userId: 'unrelated' };
  assert.equal(matchesCommunitySearch(community, 'unrelated'), false);
});
