import { strict as assert } from 'node:assert';
import { test } from 'node:test';
import { defaultResultFilter, matchesResult } from '../src/resultFilters.ts';

const row = { fields: { title: 'Cafe One', category: 'Cafe', address: 'Toronto', review_rating: '4.5', review_count: '123', website: 'https://example.com', emails: '["hello@example.com"]' } };
test('combines search, thresholds, category and presence filters', () => {
  const f = { ...defaultResultFilter(), minRating: 4, minReviews: 100, categories: ['Cafe'], website: 'yes', email: 'yes' };
  assert.equal(matchesResult(row, 'TORONTO', f), true);
  assert.equal(matchesResult(row, 'TORONTO', { ...f, minRating: 4.6 }), false);
  assert.equal(matchesResult(row, '', { ...f, minReviews: 124 }), false);
  assert.equal(matchesResult(row, '', { ...f, categories: [] }), false);
  assert.equal(matchesResult(row, '', { ...f, website: 'no' }), false);
  assert.equal(matchesResult(row, '', { ...f, email: 'no' }), false);
});
test('missing values remain visible until a relevant filter is set', () => {
  const missing = { fields: { title: 'Unknown' } }, f = defaultResultFilter();
  assert.equal(matchesResult(missing, '', f), true);
  assert.equal(matchesResult(missing, '', { ...f, minRating: 1 }), false);
  assert.equal(matchesResult(missing, '', { ...f, minReviews: 1 }), false);
  assert.equal(matchesResult(missing, '', { ...f, website: 'no', email: 'no' }), true);
  assert.equal(matchesResult(missing, '', { ...f, categories: ['Cafe'] }), false);
});
