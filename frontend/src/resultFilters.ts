export type ResultFilter = {
  minRating: number;
  minReviews: number;
  categories: string[] | null;
  website: 'all' | 'yes' | 'no';
  email: 'all' | 'yes' | 'no';
};
export type FilterableResult = { fields?: Record<string, string>; name?: string; category?: string; address?: string; rating?: string; reviews?: string; website?: string };
export function defaultResultFilter(): ResultFilter {
  return { minRating: 0, minReviews: 0, categories: null, website: 'all', email: 'all' };
}
export function matchesResult(row: FilterableResult, query: string, filter: ResultFilter): boolean {
  const fields = row.fields ?? {};
  const category = fields.category || row.category || '';
  const text = `${fields.title || row.name || ''} ${category} ${fields.address || row.address || ''}`.toLowerCase();
  if (!text.includes(query.trim().toLowerCase())) return false;
  const ratingText = fields.review_rating || row.rating || '';
  const reviewText = fields.review_count || row.reviews || '';
  const rating = Number(ratingText), reviews = Number(reviewText.replace(/,/g, ''));
  if (filter.minRating > 0 && (!ratingText || !Number.isFinite(rating) || rating < filter.minRating)) return false;
  if (filter.minReviews > 0 && (!reviewText || !Number.isFinite(reviews) || reviews < filter.minReviews)) return false;
  if (filter.categories !== null && !filter.categories.includes(category)) return false;
  const website = Boolean((fields.website || row.website || '').trim());
  const email = Boolean((fields.emails || '').trim());
  if (filter.website !== 'all' && website !== (filter.website === 'yes')) return false;
  if (filter.email !== 'all' && email !== (filter.email === 'yes')) return false;
  return true;
}
