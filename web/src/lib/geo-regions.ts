export type MacroRegion = "apac" | "eu" | "am" | "mea"

export interface CountryGeoInfo {
  name: string
  zhName: string
  lat: number
  lng: number
  region: MacroRegion
}

/**
 * ISO 3166-1 alpha-2 country/region coordinates & localized names
 * (aligned with dr5hn/countries-states-cities-database & Surbowl/world-geo-json-zh).
 */
export const COUNTRY_COORDS: Record<string, CountryGeoInfo> = {
  US: { name: "United States", zhName: "美国", lat: 39.8, lng: -98.6, region: "am" },
  CA: { name: "Canada", zhName: "加拿大", lat: 56.1, lng: -106.3, region: "am" },
  MX: { name: "Mexico", zhName: "墨西哥", lat: 23.6, lng: -102.6, region: "am" },
  BR: { name: "Brazil", zhName: "巴西", lat: -14.2, lng: -51.9, region: "am" },
  AR: { name: "Argentina", zhName: "阿根廷", lat: -38.4, lng: -63.6, region: "am" },
  CL: { name: "Chile", zhName: "智利", lat: -35.7, lng: -71.5, region: "am" },
  CO: { name: "Colombia", zhName: "哥伦比亚", lat: 4.6, lng: -74.3, region: "am" },
  PE: { name: "Peru", zhName: "秘鲁", lat: -9.2, lng: -75.0, region: "am" },
  UY: { name: "Uruguay", zhName: "乌拉圭", lat: -32.5, lng: -55.8, region: "am" },
  EC: { name: "Ecuador", zhName: "厄瓜多尔", lat: -1.8, lng: -78.2, region: "am" },
  VE: { name: "Venezuela", zhName: "委内瑞拉", lat: 6.4, lng: -66.6, region: "am" },
  PA: { name: "Panama", zhName: "巴拿马", lat: 8.5, lng: -80.8, region: "am" },
  CR: { name: "Costa Rica", zhName: "哥斯达黎加", lat: 9.7, lng: -83.8, region: "am" },
  GT: { name: "Guatemala", zhName: "危地马拉", lat: 15.8, lng: -90.2, region: "am" },
  GB: { name: "United Kingdom", zhName: "英国", lat: 55.4, lng: -3.4, region: "eu" },
  UK: { name: "United Kingdom", zhName: "英国", lat: 55.4, lng: -3.4, region: "eu" },
  IE: { name: "Ireland", zhName: "爱尔兰", lat: 53.4, lng: -8.2, region: "eu" },
  FR: { name: "France", zhName: "法国", lat: 46.2, lng: 2.2, region: "eu" },
  DE: { name: "Germany", zhName: "德国", lat: 51.2, lng: 10.5, region: "eu" },
  NL: { name: "Netherlands", zhName: "荷兰", lat: 52.1, lng: 5.3, region: "eu" },
  BE: { name: "Belgium", zhName: "比利时", lat: 50.5, lng: 4.5, region: "eu" },
  LU: { name: "Luxembourg", zhName: "卢森堡", lat: 49.8, lng: 6.1, region: "eu" },
  CH: { name: "Switzerland", zhName: "瑞士", lat: 46.8, lng: 8.2, region: "eu" },
  AT: { name: "Austria", zhName: "奥地利", lat: 47.5, lng: 14.6, region: "eu" },
  IT: { name: "Italy", zhName: "意大利", lat: 41.9, lng: 12.6, region: "eu" },
  ES: { name: "Spain", zhName: "西班牙", lat: 40.5, lng: -3.7, region: "eu" },
  PT: { name: "Portugal", zhName: "葡萄牙", lat: 39.4, lng: -8.2, region: "eu" },
  SE: { name: "Sweden", zhName: "瑞典", lat: 60.1, lng: 18.6, region: "eu" },
  NO: { name: "Norway", zhName: "挪威", lat: 60.5, lng: 8.5, region: "eu" },
  FI: { name: "Finland", zhName: "芬兰", lat: 61.9, lng: 25.7, region: "eu" },
  DK: { name: "Denmark", zhName: "丹麦", lat: 56.3, lng: 9.5, region: "eu" },
  PL: { name: "Poland", zhName: "波兰", lat: 51.9, lng: 19.1, region: "eu" },
  CZ: { name: "Czechia", zhName: "捷克", lat: 49.8, lng: 15.5, region: "eu" },
  SK: { name: "Slovakia", zhName: "斯洛伐克", lat: 48.7, lng: 19.7, region: "eu" },
  SI: { name: "Slovenia", zhName: "斯洛文尼亚", lat: 46.2, lng: 15.0, region: "eu" },
  HR: { name: "Croatia", zhName: "克罗地亚", lat: 45.1, lng: 15.2, region: "eu" },
  RS: { name: "Serbia", zhName: "塞尔维亚", lat: 44.0, lng: 21.0, region: "eu" },
  BG: { name: "Bulgaria", zhName: "保加利亚", lat: 42.7, lng: 25.5, region: "eu" },
  LT: { name: "Lithuania", zhName: "立陶宛", lat: 55.2, lng: 23.9, region: "eu" },
  LV: { name: "Latvia", zhName: "拉脱维亚", lat: 56.9, lng: 24.6, region: "eu" },
  EE: { name: "Estonia", zhName: "爱沙尼亚", lat: 58.6, lng: 25.0, region: "eu" },
  IS: { name: "Iceland", zhName: "冰岛", lat: 64.9, lng: -19.0, region: "eu" },
  CY: { name: "Cyprus", zhName: "塞浦路斯", lat: 35.1, lng: 33.4, region: "eu" },
  MT: { name: "Malta", zhName: "马耳他", lat: 35.9, lng: 14.4, region: "eu" },
  GR: { name: "Greece", zhName: "希腊", lat: 39.1, lng: 21.8, region: "eu" },
  RO: { name: "Romania", zhName: "罗马尼亚", lat: 45.9, lng: 25.0, region: "eu" },
  HU: { name: "Hungary", zhName: "匈牙利", lat: 47.2, lng: 19.5, region: "eu" },
  UA: { name: "Ukraine", zhName: "乌克兰", lat: 48.4, lng: 31.2, region: "eu" },
  RU: { name: "Russia", zhName: "俄罗斯", lat: 61.5, lng: 105.3, region: "eu" },
  TR: { name: "Turkey", zhName: "土耳其", lat: 39.0, lng: 35.2, region: "mea" },
  IL: { name: "Israel", zhName: "以色列", lat: 31.0, lng: 34.9, region: "mea" },
  AE: { name: "UAE", zhName: "阿联酋", lat: 23.4, lng: 53.8, region: "mea" },
  SA: { name: "Saudi Arabia", zhName: "沙特阿拉伯", lat: 23.9, lng: 45.1, region: "mea" },
  QA: { name: "Qatar", zhName: "卡塔尔", lat: 25.3, lng: 51.2, region: "mea" },
  KW: { name: "Kuwait", zhName: "科威特", lat: 29.3, lng: 47.5, region: "mea" },
  BH: { name: "Bahrain", zhName: "巴林", lat: 26.0, lng: 50.6, region: "mea" },
  OM: { name: "Oman", zhName: "阿曼", lat: 21.0, lng: 57.0, region: "mea" },
  ZA: { name: "South Africa", zhName: "南非", lat: -30.6, lng: 22.9, region: "mea" },
  EG: { name: "Egypt", zhName: "埃及", lat: 26.8, lng: 30.8, region: "mea" },
  NG: { name: "Nigeria", zhName: "尼日利亚", lat: 9.1, lng: 8.7, region: "mea" },
  KE: { name: "Kenya", zhName: "肯尼亚", lat: -0.02, lng: 37.9, region: "mea" },
  MA: { name: "Morocco", zhName: "摩洛哥", lat: 31.8, lng: -7.1, region: "mea" },
  TN: { name: "Tunisia", zhName: "突尼斯", lat: 33.9, lng: 9.5, region: "mea" },
  EU: { name: "Europe", zhName: "欧洲", lat: 50.1, lng: 10.5, region: "eu" },
  IN: { name: "India", zhName: "印度", lat: 20.6, lng: 79.0, region: "apac" },
  SG: { name: "Singapore", zhName: "新加坡", lat: 1.35, lng: 103.8, region: "apac" },
  MY: { name: "Malaysia", zhName: "马来西亚", lat: 4.2, lng: 101.9, region: "apac" },
  TH: { name: "Thailand", zhName: "泰国", lat: 15.9, lng: 100.9, region: "apac" },
  VN: { name: "Vietnam", zhName: "越南", lat: 14.1, lng: 108.3, region: "apac" },
  ID: { name: "Indonesia", zhName: "印尼", lat: -0.8, lng: 113.9, region: "apac" },
  PH: { name: "Philippines", zhName: "菲律宾", lat: 12.9, lng: 121.8, region: "apac" },
  KH: { name: "Cambodia", zhName: "柬埔寨", lat: 12.6, lng: 105.0, region: "apac" },
  LA: { name: "Laos", zhName: "老挝", lat: 19.9, lng: 102.5, region: "apac" },
  MM: { name: "Myanmar", zhName: "缅甸", lat: 21.9, lng: 95.9, region: "apac" },
  BD: { name: "Bangladesh", zhName: "孟加拉国", lat: 23.7, lng: 90.4, region: "apac" },
  LK: { name: "Sri Lanka", zhName: "斯里兰卡", lat: 7.9, lng: 80.8, region: "apac" },
  NP: { name: "Nepal", zhName: "尼泊尔", lat: 28.4, lng: 84.1, region: "apac" },
  PK: { name: "Pakistan", zhName: "巴基斯坦", lat: 30.4, lng: 69.3, region: "apac" },
  KZ: { name: "Kazakhstan", zhName: "哈萨克斯坦", lat: 48.0, lng: 66.9, region: "apac" },
  MN: { name: "Mongolia", zhName: "蒙古", lat: 46.9, lng: 103.8, region: "apac" },
  HK: { name: "Hong Kong", zhName: "香港", lat: 22.3, lng: 114.2, region: "apac" },
  MO: { name: "Macau", zhName: "澳门", lat: 22.2, lng: 113.5, region: "apac" },
  TW: { name: "Taiwan", zhName: "台湾", lat: 23.7, lng: 121.0, region: "apac" },
  CN: { name: "China", zhName: "中国", lat: 35.9, lng: 104.2, region: "apac" },
  JP: { name: "Japan", zhName: "日本", lat: 36.2, lng: 138.3, region: "apac" },
  KR: { name: "South Korea", zhName: "韩国", lat: 35.9, lng: 127.8, region: "apac" },
  AU: { name: "Australia", zhName: "澳大利亚", lat: -25.3, lng: 133.8, region: "apac" },
  NZ: { name: "New Zealand", zhName: "新西兰", lat: -40.9, lng: 174.9, region: "apac" },
  SY: { name: "Syria", zhName: "叙利亚", lat: 38, lng: 35, region: "mea" },
  AZ: { name: "Azerbaijan", zhName: "阿塞拜疆", lat: 40.5, lng: 47.5, region: "apac" },
  CM: { name: "Cameroon", zhName: "喀麦隆", lat: 6, lng: 12, region: "mea" },
  DO: { name: "Dominican Republic", zhName: "多明尼加", lat: 19, lng: -70.6667, region: "am" },
  LY: { name: "Libya", zhName: "利比亚", lat: 25, lng: 17, region: "mea" },
  CD: { name: "DR Congo", zhName: "民主刚果", lat: 0, lng: 25, region: "mea" },
  IQ: { name: "Iraq", zhName: "伊拉克", lat: 33, lng: 44, region: "mea" },
  KG: { name: "Kyrgyzstan", zhName: "吉尔吉斯斯坦", lat: 41, lng: 75, region: "apac" },
  LB: { name: "Lebanon", zhName: "黎巴嫩", lat: 33.8333, lng: 35.8333, region: "mea" },
  NI: { name: "Nicaragua", zhName: "尼加拉瓜", lat: 13, lng: -85, region: "am" },
}

const COUNTRY_ALIASES: Record<string, string> = {
  JAPAN: "JP",
  "UNITED STATES": "US",
  "UNITED STATES OF AMERICA": "US",
  USA: "US",
  "HONG KONG": "HK",
  "HONG KONG SAR CHINA": "HK",
  "HONG KONG SAR": "HK",
  SINGAPORE: "SG",
  TAIWAN: "TW",
  "TAIWAN PROVINCE OF CHINA": "TW",
  "TAIWAN, CHINA": "TW",
  "SOUTH KOREA": "KR",
  KOREA: "KR",
  "KOREA, REPUBLIC OF": "KR",
  "REPUBLIC OF KOREA": "KR",
  "UNITED KINGDOM": "GB",
  "GREAT BRITAIN": "GB",
  "REPUBLIC OF IRELAND": "IE",
  GERMANY: "DE",
  FRANCE: "FR",
  NETHERLANDS: "NL",
  CANADA: "CA",
  AUSTRALIA: "AU",
  TURKEY: "TR",
  TURKIYE: "TR",
  RUSSIA: "RU",
  "RUSSIAN FEDERATION": "RU",
  INDIA: "IN",
  CHINA: "CN",
  "VIET NAM": "VN",
  VIETNAM: "VN",
  THAILAND: "TH",
  MALAYSIA: "MY",
  INDONESIA: "ID",
  PHILIPPINES: "PH",
  BRAZIL: "BR",
  SWITZERLAND: "CH",
  SWEDEN: "SE",
  ITALY: "IT",
  SPAIN: "ES",
  POLAND: "PL",
  IRELAND: "IE",
  "UNITED ARAB EMIRATES": "AE",
  UAE: "AE",
  "CZECH REPUBLIC": "CZ",
  MACAO: "MO",
  "MACAU SAR CHINA": "MO",
  "MACAO SAR CHINA": "MO",
}

function canonicalIso(code: string): string {
  return code === "UK" ? "GB" : code
}

export function lookupCountryGeo(
  raw: string,
): (CountryGeoInfo & { isoCode: string }) | null {
  const trimmed = raw.trim()
  const key = trimmed.toUpperCase()
  if (!key) return null

  const exact = COUNTRY_COORDS[key]
  if (exact) return { ...exact, isoCode: canonicalIso(key) }

  const alias = COUNTRY_ALIASES[key]
  if (alias) {
    const info = COUNTRY_COORDS[alias]
    if (info) return { ...info, isoCode: canonicalIso(alias) }
  }

  for (const [isoCode, info] of Object.entries(COUNTRY_COORDS)) {
    if (info.name.toUpperCase() === key || info.zhName.toUpperCase() === key) {
      return { ...info, isoCode: canonicalIso(isoCode) }
    }
  }

  return null
}

const FLAG_OVERRIDES: Record<string, string> = {
  UK: "GB",
}

/**
 * Convert a 2-letter ISO 3166-1 alpha-2 code into its regional-indicator
 * flag emoji (e.g. `JP -> 🇯🇵`, `UK -> 🇬🇧`, `EU -> 🇪🇺`).
 * Falls back to `🌐` for anything that is not a valid 2-letter code.
 */
export function isoToFlag(code: string): string {
  const raw = code.trim().toUpperCase()
  if (!raw) return "🌐"
  const normalized = FLAG_OVERRIDES[raw] ?? raw
  if (!/^[A-Z]{2}$/.test(normalized)) return "🌐"
  const offset = 0x1f1e6
  const first = normalized.charCodeAt(0) - 65
  const second = normalized.charCodeAt(1) - 65
  if (first < 0 || first > 25 || second < 0 || second > 25) return "🌐"
  return String.fromCodePoint(offset + first, offset + second)
}

function roundAlpha(value: number): number {
  return Number(Math.min(1, Math.max(0, value)).toFixed(3))
}

/**
 * Convert a CSS color (`#rgb`, `#rgba`, `#rrggbb`, `#rrggbbaa`, `rgb(...)`,
 * `rgba(...)`) into an `rgba()` string with the requested alpha multiplier.
 */
export function hexToRgba(color: string, alpha: number): string {
  const clamped = Math.min(1, Math.max(0, Number.isFinite(alpha) ? alpha : 1))
  const value = color.trim()

  if (value.startsWith("#")) {
    const hex = value.slice(1)
    if (hex.length === 3 || hex.length === 4) {
      const r = Number.parseInt(hex.slice(0, 1).repeat(2), 16)
      const g = Number.parseInt(hex.slice(1, 2).repeat(2), 16)
      const b = Number.parseInt(hex.slice(2, 3).repeat(2), 16)
      const baseAlpha =
        hex.length === 4 ? Number.parseInt(hex.slice(3, 4).repeat(2), 16) / 255 : 1
      if (Number.isFinite(r) && Number.isFinite(g) && Number.isFinite(b)) {
        return `rgba(${r}, ${g}, ${b}, ${roundAlpha(clamped * baseAlpha)})`
      }
    }
    if (hex.length === 6 || hex.length === 8) {
      const r = Number.parseInt(hex.slice(0, 2), 16)
      const g = Number.parseInt(hex.slice(2, 4), 16)
      const b = Number.parseInt(hex.slice(4, 6), 16)
      const baseAlpha =
        hex.length === 8 ? Number.parseInt(hex.slice(6, 8), 16) / 255 : 1
      if (Number.isFinite(r) && Number.isFinite(g) && Number.isFinite(b)) {
        return `rgba(${r}, ${g}, ${b}, ${roundAlpha(clamped * baseAlpha)})`
      }
    }
  }

  const rgbMatch = /^rgba?\(([^)]*)\)$/i.exec(value)
  if (rgbMatch) {
    const body = rgbMatch[1] ?? ""
    const parts = body.split(/[,/\s]+/).filter((part) => part.length > 0)
    if (parts.length >= 3) {
      const r = Number.parseFloat(parts[0] ?? "0")
      const g = Number.parseFloat(parts[1] ?? "0")
      const b = Number.parseFloat(parts[2] ?? "0")
      const baseAlpha = parts.length >= 4 ? Number.parseFloat(parts[3] ?? "1") : 1
      if (Number.isFinite(r) && Number.isFinite(g) && Number.isFinite(b)) {
        const safeBase = Number.isFinite(baseAlpha) ? baseAlpha : 1
        return `rgba(${Math.round(r)}, ${Math.round(g)}, ${Math.round(b)}, ${roundAlpha(
          clamped * safeBase,
        )})`
      }
    }
  }

  return `rgba(0, 0, 0, ${roundAlpha(clamped)})`
}
