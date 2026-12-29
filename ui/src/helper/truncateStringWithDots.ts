export function truncateStringWithDots(str: string, maxLength: number, suffix = '...'): string {
  if (str.length > maxLength) {
    const end = Math.max(0, Math.trunc(maxLength));
    const last = str.charCodeAt(end - 1);
    const next = str.charCodeAt(end);
    if (last >= 0xd800 && last <= 0xdbff && next >= 0xdc00 && next <= 0xdfff) {
      return str.substring(0, end - 1) + suffix;
    }
    return str.substring(0, maxLength) + suffix;
  }
  return str;
}
