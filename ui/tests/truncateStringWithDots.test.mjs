import assert from 'node:assert/strict';
import test from 'node:test';
import { truncateStringWithDots } from '../src/helper/truncateStringWithDots.ts';

test('truncates at complete code point boundaries within the UTF-16 limit', () => {
  assert.equal(truncateStringWithDots('ab😀😀😀cd😀😀ef', 3), 'ab...');
  assert.equal(truncateStringWithDots('ab😀😀😀cd😀😀ef', 4), 'ab😀...');
  assert.equal(truncateStringWithDots('😀😺😁hello', 3), '😀...');
  assert.equal(truncateStringWithDots('😀abc', 1), '...');
  assert.equal(truncateStringWithDots('ab😀', 3, '~~'), 'ab~~');
  assert.equal(truncateStringWithDots('ab😀', 4), 'ab😀');
});

test('handles the filename limit and long input', () => {
  assert.equal(truncateStringWithDots('1234567890123456789😀.txt', 20), '1234567890123456789...');
  assert.equal(truncateStringWithDots('ab😀' + 'x'.repeat(1000), 3), 'ab...');
});

test('preserves ordinary and boundary behavior', () => {
  assert.equal(truncateStringWithDots('abcdef', 3), 'abc...');
  assert.equal(truncateStringWithDots('abc', 3), 'abc');
  assert.equal(truncateStringWithDots('abc', 1000), 'abc');
  assert.equal(truncateStringWithDots('abc', 0), '...');
  assert.equal(truncateStringWithDots('abc', -1), '...');
  assert.equal(truncateStringWithDots('abcdef', 3.5, '!'), 'abc!');
});
