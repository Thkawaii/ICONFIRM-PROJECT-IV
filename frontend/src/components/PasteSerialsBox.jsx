import { useState } from 'react';

// ---------------------------------------------------------------------------
// กล่องวางหมายเลขเครื่องยกชุด
//
// ใช้โครงเดียวกับกล่อง "วางข้อความ" ในฟอร์มเพิ่มใบอนุญาตนำเข้า (AddImportLicenseModal)
// คือกางอยู่ในฟอร์มเลย ไม่ใช่เด้งเป็น popup ทับหน้าจอ — คนจะได้เห็นรายการที่กรอกไว้
// อยู่ข้าง ๆ ตอนวาง ไม่ต้องปิดกล่องก่อนถึงจะรู้ว่าทับของเดิมไปหรือเปล่า
//
// ต่างจากของใบนำเข้าตรงที่รับแค่ "หมายเลขเครื่อง" คอลัมน์เดียว
// ใบนำเข้าต้องการหมายเลขการผลิตคู่มาด้วย แต่การตัดสต็อกไม่ได้ใช้เลขนั้น
// ---------------------------------------------------------------------------

// parseSerialText: แกะหมายเลขเครื่องออกจากข้อความที่วางมา
//
// รองรับรูปแบบที่เจอจริงตอนคัดลอกจาก Excel / Notepad:
//
//	878270000101                          บรรทัดละหนึ่งเครื่อง
//	878270000101 → 300234031527390        คัดมาสองคอลัมน์ (แท็บคั่น) — เอาช่องแรก
//	1 → 878270000101 → 3002340...         ติดคอลัมน์ "ลำดับ" มาด้วย — ตัดช่องแรกทิ้ง
//	878270000101, 878270000102            คั่นด้วยจุลภาค
//	878270000101 878270000102             คั่นด้วยเว้นวรรคเดี่ยว
//
// แยก "คอลัมน์" ออกจาก "รายการ" ด้วยตัวคั่นคนละชุด:
//
//   แท็บ และเว้นวรรคตั้งแต่สองตัว = คั่นคอลัมน์  → เอาเฉพาะช่องแรก
//                                                 ช่องหลังเป็นหมายเลขการผลิตซึ่งไม่ได้ใช้
//   จุลภาค อัฒภาค และเว้นวรรคเดี่ยว = คั่นรายการ → เอาทุกตัวเป็นหมายเลขเครื่อง
//
// จุลภาคต้องอยู่ฝั่ง "รายการ" ไม่ใช่ฝั่ง "คอลัมน์" — คนพิมพ์เองมักคั่นด้วยจุลภาค
// ส่วน Excel คัดลอกมาให้แท็บเสมอ ถ้าตีจุลภาคเป็นคอลัมน์ บรรทัดที่พิมพ์
// "เลข1, เลข2, เลข3" จะเหลือแค่ตัวแรกตัวเดียวเงียบ ๆ
//
// เลขซ้ำตัดออกให้ เพราะคัดลอกจากไฟล์มักติดแถวซ้ำมาด้วย
export function parseSerialText(text) {
  const seen = new Set();
  const out = [];

  const take = v => {
    const no = String(v || '').trim();
    if (!no) return;
    const key = no.toUpperCase();
    if (seen.has(key)) return;
    seen.add(key);
    out.push(no);
  };

  for (const line of String(text || '').split(/\r?\n/)) {
    if (!line.trim()) continue;

    let columns = line.split(/\t|\s{2,}/).map(c => c.trim()).filter(Boolean);
    if (columns.length === 0) continue;

    // ช่องแรกเป็นเลขลำดับสั้น ๆ (1, 2, 3...) และยังมีช่องอื่นต่อ = คอลัมน์ "ลำดับ" ตัดทิ้ง
    // หมายเลขเครื่องจริงยาว 12 หลัก จึงไม่มีทางถูกตัดทิ้งเพราะกติกานี้
    if (columns.length > 1 && /^\d{1,3}$/.test(columns[0])) columns = columns.slice(1);
    if (columns.length === 0) continue;

    // เอาเฉพาะคอลัมน์แรก แล้วแตกเป็นรายการอีกชั้น
    for (const word of columns[0].split(/[,;]+|\s+/)) take(word);
  }
  return out;
}

export default function PasteSerialsBox({
  open,
  onCancel,
  onApply,
  label = 'วางข้อความหรือกรอก (หมายเลขเครื่อง)',
  id = 'paste-serials'
}) {
  const [text, setText] = useState('');
  if (!open) return null;

  const found = parseSerialText(text);

  function apply() {
    if (found.length === 0) return;
    onApply(found);
    setText('');
  }

  function cancel() {
    setText('');
    onCancel?.();
  }

  return <div className="ail-paste">
      <label className="elp-label" htmlFor={id}>{label}</label>

      <textarea id={id} className="elp-input elp-textarea" rows={5} value={text} onChange={e => setText(e.target.value)} placeholder={'878270000101\n878270000102\n878270000103'} autoFocus />

      {/* บอกผลการแกะทันทีที่พิมพ์ ไม่ต้องกดก่อนแล้วค่อยรู้ว่าได้กี่ตัว
          คัดลอกมาสองคอลัมน์แล้วระบบหยิบผิดช่อง จะเห็นตั้งแต่ตรงนี้ ไม่ใช่หลังกดเพิ่ม */}
      {text.trim() !== '' && <div className="ail-paste-found">
          {found.length > 0 ? <>
              <span className="ail-paste-found-count">พบ {found.length} หมายเลข</span>
              {found.slice(0, 12).map(no => <span className="sic-cut-unit" key={no}>{no}</span>)}
              {found.length > 12 && <span className="ail-paste-found-more">และอีก {found.length - 12}</span>}
            </> : <span className="ail-paste-found-none">อ่านหมายเลขเครื่องจากข้อความที่วางไม่ได้</span>}
        </div>}

      <div className="ail-paste-actions">
        <button type="button" className="ail-btn-ghost" onClick={cancel}>
          ยกเลิก
        </button>
        <button type="button" className="wh-issue-btn" onClick={apply} disabled={found.length === 0}>
          เพิ่มเข้ารายการ
        </button>
      </div>
    </div>;
}
