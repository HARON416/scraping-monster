export function splitSearchTerms(value: string): string[] {
  return value.split(',').map(term => term.trim()).filter(Boolean);
}

export function buildLocationQueries(keywords: string, locations: string, country: string): string[] {
  const selectedCountry = country.trim();
  if (!selectedCountry) return [];
  const queries: string[] = [];
  for (const keyword of splitSearchTerms(keywords)) {
    for (const location of splitSearchTerms(locations)) {
      queries.push(`${keyword} in ${location}, ${selectedCountry}`);
    }
  }
  return queries;
}
