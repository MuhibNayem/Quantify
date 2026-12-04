// Barcode normalisation and validation shared by every scan entry point.
// Country-neutral: handles any GS1 prefix, UPC-E, ISBN/ISSN, GS1 element
// strings and Digital Link URLs, AIM prefixes, and non-ASCII digits.

export type Symbology =
	| 'EAN-13'
	| 'EAN-8'
	| 'UPC-A'
	| 'UPC-E'
	| 'GTIN-14'
	| 'ISBN'
	| 'ISSN'
	| 'QR / text'
	| 'Code';

export interface ParsedCode {
	/** Value to look up and store. */
	code: string;
	/** As received from the scanner, before clean-up. */
	raw: string;
	symbology: Symbology;
	/** false when a GTIN's check digit is wrong (usually a misread). null = no check digit. */
	checksumOk: boolean | null;
	/** Who issued the number: a GS1 member organisation or a special range. */
	issuer: string | null;
}

const ND = /\p{Nd}/u;

/**
 * Convert any Unicode decimal digit (Bengali, Arabic-Indic, Persian, Devanagari,
 * Thai, full-width, …) to ASCII 0-9. Unicode lays every digit set out as runs of
 * ten consecutive code points starting at zero, so a digit's value is its
 * distance from the start of its run, modulo 10.
 */
export function asciiDigits(input: string): string {
	let out = '';
	for (const ch of input) {
		const cp = ch.codePointAt(0)!;
		if (cp >= 0x30 && cp <= 0x39) {
			out += ch;
			continue;
		}
		if (!ND.test(ch)) {
			out += ch;
			continue;
		}
		let start = cp;
		while (ND.test(String.fromCodePoint(start - 1))) start--;
		out += String((cp - start) % 10);
	}
	return out;
}

/** GS1 mod-10 check digit for an all-digit string (excluding the check digit). */
export function gs1CheckDigit(body: string): number {
	let sum = 0;
	for (let i = 0; i < body.length; i++) {
		const d = body.charCodeAt(body.length - 1 - i) - 48;
		sum += i % 2 === 0 ? d * 3 : d;
	}
	return (10 - (sum % 10)) % 10;
}

export function isValidGtin(code: string): boolean {
	if (!/^\d{8}$|^\d{12,14}$/.test(code)) return false;
	return gs1CheckDigit(code.slice(0, -1)) === Number(code[code.length - 1]);
}

/** Expand an 8-digit UPC-E (number system 0 or 1) to its 12-digit UPC-A. */
export function upcEToUpcA(upce: string): string | null {
	if (!/^[01]\d{7}$/.test(upce)) return null;
	const ns = upce[0];
	const d = upce.slice(1, 7);
	const check = upce[7];
	const last = d[5];
	let body: string;
	if (last <= '2') body = d.slice(0, 2) + last + '0000' + d.slice(2, 5);
	else if (last === '3') body = d.slice(0, 3) + '00000' + d.slice(3, 5);
	else if (last === '4') body = d.slice(0, 4) + '00000' + d[4];
	else body = d.slice(0, 5) + '0000' + last;
	return ns + body + check;
}

// GS1 company-prefix ranges (first three digits of a 13-digit GTIN). A prefix
// says which GS1 office issued the number, not where the product was made.
const GS1_RANGES: [number, number, string][] = [
	[0, 19, 'GS1 US & Canada'],
	[20, 29, 'In-store / variable measure'],
	[30, 39, 'GS1 US (drugs)'],
	[40, 49, 'In-store / restricted'],
	[50, 59, 'GS1 US (coupons)'],
	[60, 139, 'GS1 US & Canada'],
	[200, 299, 'In-store / variable measure'],
	[300, 379, 'GS1 France'],
	[380, 380, 'GS1 Bulgaria'],
	[383, 383, 'GS1 Slovenia'],
	[385, 385, 'GS1 Croatia'],
	[387, 387, 'GS1 Bosnia & Herzegovina'],
	[389, 389, 'GS1 Montenegro'],
	[390, 390, 'GS1 Kosovo'],
	[400, 440, 'GS1 Germany'],
	[450, 459, 'GS1 Japan'],
	[460, 469, 'GS1 Russia'],
	[470, 470, 'GS1 Kyrgyzstan'],
	[471, 471, 'GS1 Taiwan'],
	[474, 474, 'GS1 Estonia'],
	[475, 475, 'GS1 Latvia'],
	[476, 476, 'GS1 Azerbaijan'],
	[477, 477, 'GS1 Lithuania'],
	[478, 478, 'GS1 Uzbekistan'],
	[479, 479, 'GS1 Sri Lanka'],
	[480, 480, 'GS1 Philippines'],
	[481, 481, 'GS1 Belarus'],
	[482, 482, 'GS1 Ukraine'],
	[483, 483, 'GS1 Turkmenistan'],
	[484, 484, 'GS1 Moldova'],
	[485, 485, 'GS1 Armenia'],
	[486, 486, 'GS1 Georgia'],
	[487, 487, 'GS1 Kazakhstan'],
	[488, 488, 'GS1 Tajikistan'],
	[489, 489, 'GS1 Hong Kong'],
	[490, 499, 'GS1 Japan'],
	[500, 509, 'GS1 UK'],
	[520, 521, 'GS1 Greece'],
	[528, 528, 'GS1 Lebanon'],
	[529, 529, 'GS1 Cyprus'],
	[530, 530, 'GS1 Albania'],
	[531, 531, 'GS1 North Macedonia'],
	[535, 535, 'GS1 Malta'],
	[539, 539, 'GS1 Ireland'],
	[540, 549, 'GS1 Belgium & Luxembourg'],
	[560, 560, 'GS1 Portugal'],
	[569, 569, 'GS1 Iceland'],
	[570, 579, 'GS1 Denmark'],
	[590, 590, 'GS1 Poland'],
	[594, 594, 'GS1 Romania'],
	[599, 599, 'GS1 Hungary'],
	[600, 601, 'GS1 South Africa'],
	[603, 603, 'GS1 Ghana'],
	[604, 604, 'GS1 Senegal'],
	[606, 606, 'GS1 Somalia'],
	[608, 608, 'GS1 Bahrain'],
	[609, 609, 'GS1 Mauritius'],
	[611, 611, 'GS1 Morocco'],
	[613, 613, 'GS1 Algeria'],
	[615, 615, 'GS1 Nigeria'],
	[616, 616, 'GS1 Kenya'],
	[617, 617, 'GS1 Cameroon'],
	[618, 618, "GS1 Côte d'Ivoire"],
	[619, 619, 'GS1 Tunisia'],
	[620, 620, 'GS1 Tanzania'],
	[621, 621, 'GS1 Syria'],
	[622, 622, 'GS1 Egypt'],
	[623, 623, 'GS1 Brunei'],
	[624, 624, 'GS1 Libya'],
	[625, 625, 'GS1 Jordan'],
	[626, 626, 'GS1 Iran'],
	[627, 627, 'GS1 Kuwait'],
	[628, 628, 'GS1 Saudi Arabia'],
	[629, 629, 'GS1 UAE'],
	[630, 630, 'GS1 Qatar'],
	[631, 631, 'GS1 Namibia'],
	[632, 632, 'GS1 Rwanda'],
	[640, 649, 'GS1 Finland'],
	[680, 681, 'GS1 China'],
	[690, 699, 'GS1 China'],
	[700, 709, 'GS1 Norway'],
	[729, 729, 'GS1 Israel'],
	[730, 739, 'GS1 Sweden'],
	[740, 740, 'GS1 Guatemala'],
	[741, 741, 'GS1 El Salvador'],
	[742, 742, 'GS1 Honduras'],
	[743, 743, 'GS1 Nicaragua'],
	[744, 744, 'GS1 Costa Rica'],
	[745, 745, 'GS1 Panama'],
	[746, 746, 'GS1 Dominican Republic'],
	[750, 750, 'GS1 Mexico'],
	[754, 755, 'GS1 Canada'],
	[759, 759, 'GS1 Venezuela'],
	[760, 769, 'GS1 Switzerland & Liechtenstein'],
	[770, 771, 'GS1 Colombia'],
	[773, 773, 'GS1 Uruguay'],
	[775, 775, 'GS1 Peru'],
	[777, 777, 'GS1 Bolivia'],
	[778, 779, 'GS1 Argentina'],
	[780, 780, 'GS1 Chile'],
	[784, 784, 'GS1 Paraguay'],
	[786, 786, 'GS1 Ecuador'],
	[789, 790, 'GS1 Brazil'],
	[800, 839, 'GS1 Italy'],
	[840, 849, 'GS1 Spain'],
	[850, 850, 'GS1 Cuba'],
	[858, 858, 'GS1 Slovakia'],
	[859, 859, 'GS1 Czechia'],
	[860, 860, 'GS1 Serbia'],
	[865, 865, 'GS1 Mongolia'],
	[867, 867, 'GS1 North Korea'],
	[868, 869, 'GS1 Türkiye'],
	[870, 879, 'GS1 Netherlands'],
	[880, 881, 'GS1 South Korea'],
	[883, 883, 'GS1 Myanmar'],
	[884, 884, 'GS1 Cambodia'],
	[885, 885, 'GS1 Thailand'],
	[888, 888, 'GS1 Singapore'],
	[890, 890, 'GS1 India'],
	[893, 893, 'GS1 Vietnam'],
	[894, 894, 'GS1 Bangladesh'],
	[896, 896, 'GS1 Pakistan'],
	[899, 899, 'GS1 Indonesia'],
	[900, 919, 'GS1 Austria'],
	[930, 939, 'GS1 Australia'],
	[940, 949, 'GS1 New Zealand'],
	[950, 950, 'GS1 Global Office'],
	[951, 951, 'GS1 Global Office (EPC)'],
	[955, 955, 'GS1 Malaysia'],
	[958, 958, 'GS1 Macau'],
	[960, 969, 'GS1 Global Office (GTIN-8)'],
	[977, 977, 'Serial publication (ISSN)'],
	[978, 979, 'Book (ISBN)'],
	[980, 980, 'Refund receipt'],
	[981, 984, 'Coupon'],
	[990, 999, 'Coupon']
];

function issuerOf(code: string, symbology: Symbology): string | null {
	if (symbology === 'UPC-A' || symbology === 'UPC-E') return 'GS1 US & Canada';
	let gtin13 = '';
	if (code.length === 13) gtin13 = code;
	else if (code.length === 14) gtin13 = code.slice(1);
	else if (code.length === 12) gtin13 = '0' + code;
	else if (code.length === 8) {
		// GTIN-8 starting with 0 or 2 is a restricted (in-store) number.
		if (code[0] === '0' || code[0] === '2') return 'In-store / restricted';
		gtin13 = code;
	}
	if (!gtin13) return null;
	const p = Number(gtin13.slice(0, 3));
	const hit = GS1_RANGES.find(([a, b]) => p >= a && p <= b);
	return hit ? hit[2] : null;
}

function classify(code: string): { symbology: Symbology; checksumOk: boolean | null } {
	if (/^\d+$/.test(code)) {
		if (code.length === 13) {
			const ok = isValidGtin(code);
			if (code.startsWith('978') || code.startsWith('979')) return { symbology: 'ISBN', checksumOk: ok };
			if (code.startsWith('977')) return { symbology: 'ISSN', checksumOk: ok };
			return { symbology: 'EAN-13', checksumOk: ok };
		}
		if (code.length === 12) return { symbology: 'UPC-A', checksumOk: isValidGtin(code) };
		if (code.length === 14) return { symbology: 'GTIN-14', checksumOk: isValidGtin(code) };
		if (code.length === 8) {
			// EAN-8 and UPC-E are both 8 digits; whichever check digit fits decides.
			if (isValidGtin(code)) return { symbology: 'EAN-8', checksumOk: true };
			const upca = upcEToUpcA(code);
			if (upca && isValidGtin(upca)) return { symbology: 'UPC-E', checksumOk: true };
			return { symbology: 'EAN-8', checksumOk: false };
		}
	}
	if (/^https?:\/\//i.test(code) || code.length > 40) return { symbology: 'QR / text', checksumOk: null };
	return { symbology: 'Code', checksumOk: null };
}

const AIM_PREFIX = /^\][A-Za-z][0-9A-Za-z]/; // symbology identifier, e.g. "]E0", "]C1"
const GS1_DIGITAL_LINK = /\/01\/(\d{8,14})(?:[/?#]|$)/; // https://<any-domain>/01/<gtin>/...
const GS1_ELEMENT = /^\(?01\)?(\d{14})/; // "(01)09501101530003(17)…" or "0109501101530003…"

/** Clean a raw scan: control characters, AIM prefixes, GS1 links/element strings, non-ASCII digits. */
export function parseScan(raw: string): ParsedCode {
	let code = asciiDigits(raw)
		.replace(/[\u0000-\u001f\u007f​-‏⁠﻿]/g, '') // controls, zero-width marks
		.trim();
	code = code.replace(AIM_PREFIX, '');
	const link = code.match(GS1_DIGITAL_LINK);
	if (link) code = link[1];
	else {
		const el = code.match(GS1_ELEMENT);
		if (el && code.length > 16) code = el[1];
	}
	// A GTIN-14 with a 0 packaging indicator is the EAN-13 (or UPC-A) inside it.
	if (/^0\d{13}$/.test(code) && isValidGtin(code)) code = code.slice(1);
	if (/^0\d{12}$/.test(code) && isValidGtin(code)) code = code.slice(1); // EAN-13 "0…" = UPC-A
	const { symbology, checksumOk } = classify(code);
	return { code, raw, symbology, checksumOk, issuer: checksumOk ? issuerOf(code, symbology) : null };
}

/** Generate a valid in-store EAN-13 (GS1 reserves prefix 2xx for internal use worldwide). */
export function generateInStoreEan13(): string {
	const body = '2' + String(Date.now()).slice(-8) + String(Math.floor(Math.random() * 1000)).padStart(3, '0');
	return body + gs1CheckDigit(body);
}

/**
 * All forms one retail code may be stored or scanned as (mirrors the server's
 * BarcodeCandidates): UPC-A ⇄ EAN-13 ⇄ GTIN-14 zero padding and UPC-E expansion.
 * Lower-cased for case-insensitive SKU matching.
 */
export function codeVariants(input: string): string[] {
	const code = parseScan(input).code;
	const out = new Set<string>([code.toLowerCase()]);
	if (!/^\d+$/.test(code)) return [...out];
	const upca = code.length === 8 ? upcEToUpcA(code) : null;
	for (const base of upca ? [code, upca] : [code]) {
		const core = base.replace(/^0+/, '');
		for (const n of [12, 13, 14]) if (core.length <= n) out.add(core.padStart(n, '0'));
		out.add(base);
	}
	return [...out];
}
