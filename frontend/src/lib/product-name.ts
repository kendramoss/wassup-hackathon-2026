// A product name from a BOM's file name, for the name field the moment a
// file is picked: "FL-50 LED Floodlight - BOM Rev A.csv" -> "FL-50 LED
// Floodlight". Generic names ("export (3)", "Book1") give "".
export function nameFromFile(file: string): string {
  const n = file
    .replace(/\.[^.]+$/, "")
    .replace(/[-_\s]+[a-z]\d{6}$/i, "")
    .replace(/^\d+[-_\s]+/, "")
    .replace(/[_]+/g, " ")
    .replace(/\b(bill of materials|bom|rev(ision)?\.?\s*[a-z0-9]+|draft|final|copy|v\d+(\.\d+)*|\d{4}[-.]\d{2}([-.]\d{2})?)\b/gi, " ")
    .replace(/\([^)]*\)/g, " ")
    .replace(/\s*[-–—]\s*(?=[-–—]|$)/g, " ")
    .replace(/^\s*[-–—]\s*|\s*[-–—]\s*$/g, "")
    .replace(/\s+/g, " ")
    .trim()
    .replace(/[-–—\s]+$/, "");
  if ((n.match(/[a-z]/gi) ?? []).length < 3 || /^(export|data|sheet\d*|book\d*|untitled|new|file|parts|list)$/i.test(n)) return "";
  // "hair-dryer" -> "Hair dryer"; codes like "FL-50" keep their hyphen.
  const words = /\s/.test(n) || /\d/.test(n) ? n : n.replace(/-+/g, " ");
  return words.charAt(0).toUpperCase() + words.slice(1);
}
