// Upstream CSV fields, plus its JSON-only categories field.
export const columns = [
  ['title', 'Business name'], ['category', 'Category'], ['categories', 'All categories'],
  ['address', 'Address'], ['phone', 'Phone'], ['emails', 'Emails'], ['email_verification', 'Email verification'], ['email_search_status', 'Email search status'], ['website', 'Website'],
  ['review_rating', 'Rating'], ['review_count', 'Review count'], ['open_hours', 'Hours'],
  ['link', 'Google Maps link'], ['input_id', 'Input ID'], ['popular_times', 'Popular times'],
  ['plus_code', 'Plus code'], ['reviews_per_rating', 'Reviews per rating'],
  ['latitude', 'Latitude'], ['longitude', 'Longitude'], ['cid', 'CID'],
  ['status', 'Business status'], ['descriptions', 'Description'], ['reviews_link', 'Reviews link'],
  ['thumbnail', 'Thumbnail'], ['timezone', 'Time zone'], ['price_range', 'Price range'],
  ['data_id', 'Data ID'], ['street_view_url', 'Street View URL'], ['place_id', 'Place ID'],
  ['images', 'Images'], ['reservations', 'Reservations'], ['order_online', 'Order online'],
  ['menu', 'Menu'], ['owner', 'Owner'], ['complete_address', 'Complete address'],
  ['credit_cards_accepted', 'Credit cards accepted'], ['about', 'About']
] as const;

// Fixed widths keep short values compact without letting long values stretch every row.
export function columnWidth(key: string): number {
  if (key === 'title') return 22;
  if (['review_rating', 'review_count', 'price_range'].includes(key)) return 10;
  if (['phone', 'plus_code', 'latitude', 'longitude', 'timezone', 'status'].includes(key)) return 15;
  if (['category', 'categories'].includes(key)) return 18;
  if (['emails', 'email_verification', 'website', 'link', 'reviews_link', 'thumbnail', 'street_view_url', 'reservations', 'order_online', 'menu'].includes(key)) return 22;
  if (['address', 'complete_address', 'open_hours', 'descriptions', 'about'].includes(key)) return 25;
  return 18;
}
export const tableWidth = columns.reduce((sum, [key]) => sum + columnWidth(key), 0);
