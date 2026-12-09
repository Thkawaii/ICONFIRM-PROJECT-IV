import { countryKeys, countryLabel, COUNTRY_NONE } from '../api/licenseOverview.js';

// ---------------------------------------------------------------------------
// ธงชาติหน้าชื่อประเทศ
//
// วาดเป็น SVG ในไฟล์ ไม่ได้โหลดรูปจากข้างนอก เพราะเครื่องในโรงงานต่อเน็ตไม่ได้
// และไม่ใช้ emoji ธง (🇮🇩) เพราะ Windows ไม่มีฟอนต์ธง จะขึ้นเป็นตัวอักษร "ID" แทน
//
// ประเทศที่ยังไม่ได้วาดธงไว้ ไม่ได้ปล่อยว่าง แต่ขึ้นเป็นป้ายรหัสประเทศสองตัว
// บนพื้นกลาง ๆ ขนาดเท่าธง เพื่อให้แถวในตารางเรียงตรงกันเสมอ
// และเพิ่มประเทศใหม่ทีหลังได้โดยเติมแค่สองที่: CODES กับ FLAGS
// ---------------------------------------------------------------------------

// ชื่อประเทศ (ไทย / อังกฤษ / ตัวย่อ) → รหัส ISO สองตัว
const CODES = {
  INDONESIA: 'ID', อินโดนีเซีย: 'ID', ID: 'ID', IDN: 'ID',
  MALAYSIA: 'MY', มาเลเซีย: 'MY', MY: 'MY', MYS: 'MY',
  THAILAND: 'TH', ไทย: 'TH', ประเทศไทย: 'TH', TH: 'TH', THA: 'TH',
  SINGAPORE: 'SG', สิงคโปร์: 'SG', SG: 'SG', SGP: 'SG',
  VIETNAM: 'VN', 'VIET NAM': 'VN', เวียดนาม: 'VN', VN: 'VN', VNM: 'VN',
  PHILIPPINES: 'PH', ฟิลิปปินส์: 'PH', PH: 'PH', PHL: 'PH',
  LAOS: 'LA', LAO: 'LA', 'LAO PDR': 'LA', ลาว: 'LA', LA: 'LA',
  CAMBODIA: 'KH', กัมพูชา: 'KH', KH: 'KH', KHM: 'KH',
  MYANMAR: 'MM', BURMA: 'MM', เมียนมา: 'MM', พม่า: 'MM', MM: 'MM',
  BRUNEI: 'BN', บรูไน: 'BN', BN: 'BN',
  INDIA: 'IN', อินเดีย: 'IN', IN: 'IN', IND: 'IN',
  CHINA: 'CN', จีน: 'CN', CN: 'CN', CHN: 'CN',
  JAPAN: 'JP', ญี่ปุ่น: 'JP', JP: 'JP', JPN: 'JP',
  KOREA: 'KR', 'SOUTH KOREA': 'KR', เกาหลี: 'KR', KR: 'KR', KOR: 'KR',
  TAIWAN: 'TW', ไต้หวัน: 'TW', TW: 'TW',
  AUSTRALIA: 'AU', ออสเตรเลีย: 'AU', AU: 'AU', AUS: 'AU'
};

// ดาวห้าแฉก ใช้ซ้ำหลายธง
function star(cx, cy, r, fill) {
  const pts = [];
  for (let i = 0; i < 10; i++) {
    const rad = i % 2 === 0 ? r : r * 0.4;
    const a = -Math.PI / 2 + i * Math.PI / 5;
    pts.push(`${(cx + rad * Math.cos(a)).toFixed(2)},${(cy + rad * Math.sin(a)).toFixed(2)}`);
  }
  return <polygon points={pts.join(' ')} fill={fill} />;
}

// แถบแนวนอนเท่า ๆ กัน
function bands(colors, h = 14) {
  const unit = h / colors.length;
  return colors.map((c, i) => <rect key={i} x="0" y={i * unit} width="20" height={unit + 0.02} fill={c} />);
}

// ธงแต่ละใบวาดบนผืนขนาด 20 × 14
const FLAGS = {
  ID: () => <>{bands(['#e3101e', '#ffffff'])}</>,
  MY: () => <>
      {Array.from({ length: 14 }, (_, i) => <rect key={i} x="0" y={i} width="20" height="1.02" fill={i % 2 === 0 ? '#cc0001' : '#ffffff'} />)}
      <rect x="0" y="0" width="11" height="8" fill="#010066" />
      <circle cx="4.6" cy="4" r="2.6" fill="#ffcc00" />
      <circle cx="5.6" cy="4" r="2.2" fill="#010066" />
      {star(8.4, 4, 1.9, '#ffcc00')}
    </>,
  TH: () => <>
      <rect x="0" y="0" width="20" height="14" fill="#a51931" />
      <rect x="0" y="2.33" width="20" height="9.34" fill="#f4f5f8" />
      <rect x="0" y="4.66" width="20" height="4.68" fill="#2d2a4a" />
    </>,
  SG: () => <>
      {bands(['#ed2939', '#ffffff'])}
      <circle cx="5" cy="3.5" r="2.5" fill="#ffffff" />
      <circle cx="6.2" cy="3.5" r="2.2" fill="#ed2939" />
      {star(8.3, 2.2, 0.9, '#ffffff')}
      {star(10.2, 3.4, 0.9, '#ffffff')}
      {star(9.5, 5.5, 0.9, '#ffffff')}
      {star(7.1, 5.5, 0.9, '#ffffff')}
      {star(6.4, 3.4, 0.9, '#ffffff')}
    </>,
  VN: () => <>
      <rect x="0" y="0" width="20" height="14" fill="#da251d" />
      {star(10, 7, 4, '#ffff00')}
    </>,
  PH: () => <>
      <rect x="0" y="0" width="20" height="7" fill="#0038a8" />
      <rect x="0" y="7" width="20" height="7" fill="#ce1126" />
      <polygon points="0,0 8.5,7 0,14" fill="#ffffff" />
      <circle cx="2.8" cy="7" r="1.8" fill="#fcd116" />
      {star(1, 2, 0.8, '#fcd116')}
      {star(1, 12, 0.8, '#fcd116')}
      {star(6.4, 7, 0.8, '#fcd116')}
    </>,
  LA: () => <>
      <rect x="0" y="0" width="20" height="14" fill="#ce1126" />
      <rect x="0" y="3.5" width="20" height="7" fill="#002868" />
      <circle cx="10" cy="7" r="2.6" fill="#ffffff" />
    </>,
  KH: () => <>
      <rect x="0" y="0" width="20" height="14" fill="#032ea1" />
      <rect x="0" y="3.5" width="20" height="7" fill="#e00025" />
      <rect x="8.4" y="6.6" width="3.2" height="2.6" fill="#ffffff" />
      <polygon points="10,4.2 11.6,6.6 8.4,6.6" fill="#ffffff" />
      <polygon points="7.6,5.6 8.8,7.2 6.4,7.2" fill="#ffffff" />
      <polygon points="12.4,5.6 13.6,7.2 11.2,7.2" fill="#ffffff" />
    </>,
  MM: () => <>
      {bands(['#fecb00', '#34b233', '#ea2839'])}
      {star(10, 7.4, 4.2, '#ffffff')}
    </>,
  BN: () => <>
      <rect x="0" y="0" width="20" height="14" fill="#f7e017" />
      <polygon points="0,3 20,9 20,12 0,6" fill="#ffffff" />
      <polygon points="0,6 20,12 20,14 0,8" fill="#000000" />
      <circle cx="10" cy="7" r="2.2" fill="#cf1126" />
    </>,
  IN: () => <>
      {bands(['#ff9933', '#ffffff', '#138808'])}
      <circle cx="10" cy="7" r="2.1" fill="none" stroke="#000088" strokeWidth="0.7" />
    </>,
  CN: () => <>
      <rect x="0" y="0" width="20" height="14" fill="#de2910" />
      {star(4, 4, 2.6, '#ffde00')}
      {star(8.2, 1.7, 0.9, '#ffde00')}
      {star(9.6, 3.6, 0.9, '#ffde00')}
      {star(9.6, 6, 0.9, '#ffde00')}
      {star(8.2, 7.8, 0.9, '#ffde00')}
    </>,
  JP: () => <>
      <rect x="0" y="0" width="20" height="14" fill="#ffffff" />
      <circle cx="10" cy="7" r="4" fill="#bc002d" />
    </>,
  KR: () => <>
      <rect x="0" y="0" width="20" height="14" fill="#ffffff" />
      <circle cx="10" cy="7" r="3.2" fill="#cd2e3a" />
      <path d="M6.8 7a3.2 3.2 0 0 1 6.4 0 1.6 1.6 0 0 0-3.2 0 1.6 1.6 0 0 1-3.2 0z" fill="#0047a0" />
      <g fill="#000000">
        <rect x="2" y="3" width="2.6" height="0.6" transform="rotate(35 3.3 3.3)" />
        <rect x="15.4" y="3" width="2.6" height="0.6" transform="rotate(-35 16.7 3.3)" />
        <rect x="2" y="10.4" width="2.6" height="0.6" transform="rotate(-35 3.3 10.7)" />
        <rect x="15.4" y="10.4" width="2.6" height="0.6" transform="rotate(35 16.7 10.7)" />
      </g>
    </>,
  TW: () => <>
      <rect x="0" y="0" width="20" height="14" fill="#fe0000" />
      <rect x="0" y="0" width="10" height="7" fill="#000095" />
      <circle cx="5" cy="3.5" r="2.1" fill="#ffffff" />
      <circle cx="5" cy="3.5" r="1.3" fill="#000095" />
    </>,
  AU: () => <>
      <rect x="0" y="0" width="20" height="14" fill="#00247d" />
      <rect x="0" y="0" width="10" height="7" fill="#00247d" />
      <path d="M0 0l10 7M10 0L0 7" stroke="#ffffff" strokeWidth="1.4" />
      <path d="M5 0v7M0 3.5h10" stroke="#ffffff" strokeWidth="2.2" />
      <path d="M5 0v7M0 3.5h10" stroke="#cf142b" strokeWidth="1.2" />
      {star(5, 11, 1.8, '#ffffff')}
      {star(15, 4, 1.2, '#ffffff')}
      {star(16.5, 8, 1.2, '#ffffff')}
      {star(13.5, 9.5, 1.2, '#ffffff')}
      {star(15.5, 11.5, 1.1, '#ffffff')}
    </>
};

// countryCode: หารหัส ISO จากชื่อที่เก็บไว้ ซึ่งสะกดได้หลายแบบ
export function countryCode(name) {
  const raw = String(name || '').trim().toUpperCase();
  if (!raw) return '';
  if (CODES[raw]) return CODES[raw];
  // ชื่อที่มีคำห้อยท้าย เช่น "MALAYSIA (EAST)" — ตัดเอาคำแรกที่รู้จัก
  for (const key of Object.keys(CODES)) {
    if (raw.startsWith(key)) return CODES[key];
  }
  return '';
}

// CountryFlag: ธงใบเดียว ขนาดเท่ากันเสมอ ไม่ว่าจะรู้จักประเทศนั้นหรือไม่
export function CountryFlag({
  country
}) {
  const code = countryCode(country);
  const Draw = FLAGS[code];
  if (!Draw) {
    // ไม่รู้จัก — ขึ้นตัวย่อสองตัวแรกของชื่อ ให้ยังเรียงตรงกับแถวอื่น
    const short = String(country || '').trim().slice(0, 2).toUpperCase() || '?';
    return <span className="elp-flag elp-flag-unknown" aria-hidden="true">{short}</span>;
  }
  return <svg className="elp-flag" viewBox="0 0 20 14" width="20" height="14" aria-hidden="true" focusable="false">
      <Draw />
    </svg>;
}

// CountryTag: ธง + ชื่อประเทศ รองรับใบที่ครอบหลายประเทศในช่องเดียว
// เช่น "INDONESIA , MALAYSIA" จะขึ้นธงสองใบเรียงกัน
export default function CountryTag({
  country,
  dash = '—'
}) {
  const keys = countryKeys(country);
  if (keys.length === 1 && keys[0] === COUNTRY_NONE) {
    return <span className="elp-country-tag elp-country-empty">{dash}</span>;
  }
  return <span className="elp-country-tag">
      {keys.map(k => <span className="elp-country-one" key={k}>
          <CountryFlag country={k} />
          <span className="elp-country-name">{countryLabel(k)}</span>
        </span>)}
    </span>;
}
