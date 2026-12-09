import { useMemo, useState } from 'react';
import { DocumentTextIcon, CubeIcon, XMarkIcon, CheckCircleIcon, PlusIcon, TrashIcon, ClipboardDocumentListIcon, ExclamationTriangleIcon } from './icons.jsx';
import { ModalShell } from './ExportLicensePanel.jsx';
import SelectField from './Selectfield.jsx';
import DatePickerField from './DatePickerField.jsx';
import { createImportLicenseManual } from '../api/importLicense.js';
import { toastSuccess } from '../lib/toast.js';

// ---------------------------------------------------------------------------
// ฟอร์มเพิ่มบัญชีใบอนุญาตนำเข้า
//
// ของเดิมข้อมูลเข้าได้ทางเดียวคืออัปไฟล์ Excel ซึ่งไม่คุ้มกับล็อตเล็ก ๆ
// เครื่องเดียวสองเครื่องก็ต้องเปิด Excel ทำไฟล์ให้หัวคอลัมน์ตรงกับที่ระบบอ่านออก
//
// ไฟล์บัญชีมี 14 คอลัมน์ แต่ 11 คอลัมน์ซ้ำกันทุกแถวในล็อตเดียวกัน
// ต่างกันจริงแค่หมายเลขเครื่องกับหมายเลขการผลิต ฟอร์มจึงแยกเป็นสองส่วน:
// ส่วนหัวกรอกครั้งเดียว แล้วต่อด้วยรายการเครื่อง เครื่องละหนึ่งแถว
// ล็อต 8 เครื่องจึงกรอก 10 ช่อง + 16 ช่อง แทนที่จะเป็น 112 ช่อง
//
// ยังเปิด Excel อยู่แล้วก็วางสองคอลัมน์ลงช่องวางได้เลย ไม่ต้องพิมพ์ทีละตัว
// ---------------------------------------------------------------------------

const BLANK_UNIT = () => ({
  key: Math.random().toString(36).slice(2),
  machineNo: '',
  productionNo: ''
});

// digitsOnly: ตัดช่องว่างและอักขระแปลกปลอมออกจากหมายเลข
//
// ให้ผลเหมือน normalizeDigitCell ฝั่ง backend ไม่งั้นเลขที่พิมพ์มือกับเลขที่มาจากไฟล์
// จะกลายเป็นคนละเลขทั้งที่เป็นเครื่องเดียวกัน (ในไฟล์จริงมีช่องว่างต่อท้ายเสมอ)
const digitsOnly = v => String(v ?? '').replace(/[^0-9A-Za-z]/g, '');

// ปลายทางที่เลือกได้ในช่อง "ส่งออกไปประเทศ"
//
// ไม่ใช่รายชื่อประเทศล้วน ๆ — ในไฟล์บัญชีช่องนี้กรอกปลายทางที่ส่งของไป
// ซึ่งมีทั้งประเทศ (Indonesia) ภูมิภาค (EU) และชื่อลูกค้า (Ariya)
// WH เอาค่านี้ไปเทียบกับช่องลูกค้าในแผน Daily Plan จึงต้องสะกดตามที่แผนใช้
//
// ที่ต้องมีรายการให้เลือก ไม่ปล่อยพิมพ์ล้วน ๆ เพราะ WH เทียบแบบตรงตัว
// (ต่างได้แค่ตัวพิมพ์กับช่องว่าง) ไม่ได้แปลงตัวย่อให้ พิมพ์ "ID" แทน "Indonesia"
// เมื่อไหร่ หน้างานจะสแกนจ่ายกล่องนั้นไม่ผ่านเลย ไม่ใช่แค่ขึ้นเตือน
//
// แต่ระบบเช็คจริงแค่ Indonesia กับ Malaysia ปลายทางอื่นไม่ได้เอาไปเทียบ
// จึงไม่ต้องกลัวพิมพ์ผิด เปิดช่อง "อื่น ๆ" ให้กรอกเองได้โดยไม่กระทบการสแกน
const EXPORT_DESTINATIONS = ['Indonesia', 'Malaysia', 'EU', 'Ariya', 'Thailand', 'Singapore', 'Vietnam', 'Philippines', 'Laos', 'Cambodia', 'Myanmar', 'Brunei', 'India', 'China', 'Japan', 'Korea', 'Taiwan', 'Australia'];

// ค่าพิเศษของตัวเลือก "อื่น ๆ" — ไม่ใช่ค่าที่บันทึกจริง ใช้สลับเป็นช่องพิมพ์เท่านั้น
const DEST_OTHER = '__other__';
const countryOptions = [{
  value: '',
  label: '— เลือกประเทศ —'
}, ...EXPORT_DESTINATIONS.map(c => ({
  value: c,
  label: c
})), {
  value: DEST_OTHER,
  label: 'อื่น ๆ'
}];

export default function AddImportLicenseModal({
  onClose,
  onSaved
}) {
  const [head, setHead] = useState({
    partNo: '',
    brand: '',
    model: '',
    licenseNo: '',
    issueDate: '',
    invoiceNo: '',
    declarationNo: '',
    exportCountry: ''
  });
  const [units, setUnits] = useState([BLANK_UNIT(), BLANK_UNIT()]);

  // เลือก "อื่น ๆ" ค้างอยู่หรือเปล่า — เก็บแยกจากค่าปลายทาง
  // ดูจากค่าว่าอยู่ในรายการไหมอย่างเดียวไม่พอ เพราะตอนเพิ่งกดเลือก ช่องยังว่าง
  // แล้วมันจะเด้งกลับไปเป็น "ยังไม่ระบุ" ทันทีจนพิมพ์ไม่ได้สักตัว
  const [destOther, setDestOther] = useState(false);
  const [pasteOpen, setPasteOpen] = useState(false);
  const [paste, setPaste] = useState('');
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');

  // หมายเลขเครื่องที่ backend บอกว่าชนกับของเดิม — เก็บเป็นรายการ ไม่ใช่ประโยคเดียว
  // ล็อตหนึ่งชนได้เป็นสิบตัว ต่อกันเป็นบรรทัดยาวแล้วตัดคำกลางเลข อ่านไม่ออกว่ามีตัวไหนบ้าง
  const [clashes, setClashes] = useState([]);
  const [tried, setTried] = useState(false);

  const set = (k, v) => setHead(h => ({
    ...h,
    [k]: v
  }));

  // แถวที่กรอกหมายเลขเครื่องไว้จริง — แถวเปล่าไม่นับ จะได้กดเพิ่มแถวเผื่อไว้ได้
  const filled = useMemo(() => units.filter(u => digitsOnly(u.machineNo) !== ''), [units]);

  // หมายเลขซ้ำกันเองในรายการ — บอกตั้งแต่ตอนพิมพ์ ไม่ใช่ให้ backend ปัดกลับมาทีหลัง
  const dupKeys = useMemo(() => {
    const count = new Map();
    for (const u of units) {
      const k = digitsOnly(u.machineNo);
      if (k) count.set(k, (count.get(k) || 0) + 1);
    }
    return new Set([...count.entries()].filter(([, n]) => n > 1).map(([k]) => k));
  }, [units]);

  // แถวที่กรอกหมายเลขเครื่องแล้ว แต่ยังไม่ได้กรอกหมายเลขการผลิต
  //
  // คู่กันเสมอในไฟล์บัญชี กรอกมาแค่ตัวเดียวคือกรอกไม่ครบ ไม่ใช่แถวเปล่า
  const missingProd = useMemo(() => new Set(units.filter(u => digitsOnly(u.machineNo) !== '' && digitsOnly(u.productionNo) === '').map(u => u.key)), [units]);
  const errors = useMemo(() => {
    const e = {};
    if (!head.licenseNo.trim()) e.licenseNo = 'กรุณากรอกเลขที่ใบอนุญาตนำเข้า';
    if (!head.issueDate) e.issueDate = 'กรุณาเลือกวันที่ออกใบอนุญาต';
    if (!head.partNo.trim()) e.partNo = 'กรุณากรอก PART NO.';
    if (!head.brand.trim()) e.brand = 'กรุณากรอกตราอักษร';
    if (!head.model.trim()) e.model = 'กรุณากรอกแบบ / รุ่น';
    if (!head.invoiceNo.trim()) e.invoiceNo = 'กรุณากรอกเลขอินวอยซ์นำเข้า';
    if (!head.declarationNo.trim()) e.declarationNo = 'กรุณากรอกเลขใบขนสินค้าขาเข้า';
    if (!head.exportCountry.trim()) e.exportCountry = 'กรุณาเลือกประเทศปลายทาง';
    if (filled.length === 0) {
      e.units = 'กรุณากรอกหมายเลขเครื่องอย่างน้อย 1 เครื่อง';
    } else if (dupKeys.size > 0) {
      e.units = `หมายเลขเครื่องซ้ำกันเองในรายการ: ${[...dupKeys].join(', ')}`;
    } else if (missingProd.size > 0) {
      e.units = `ยังไม่ได้กรอกหมายเลขการผลิต ${missingProd.size} แถว`;
    }
    return e;
  }, [head, filled, dupKeys, missingProd]);

  const shown = tried ? errors : {};

  function updateUnit(key, field, value) {
    setUnits(list => list.map(u => u.key === key ? {
      ...u,
      [field]: value
    } : u));
  }

  function removeUnit(key) {
    setUnits(list => list.length <= 1 ? [BLANK_UNIT()] : list.filter(u => u.key !== key));
  }

  // วางจาก Excel — รับทั้งสองคอลัมน์ (หมายเลขเครื่อง + หมายเลขการผลิต) และคอลัมน์เดียว
  //
  // คัดลอกจาก Excel มาจะได้แท็บคั่นคอลัมน์ ขึ้นบรรทัดใหม่คั่นแถว
  // เผื่อกรณีคัดมาทั้งตารางที่มีคอลัมน์ "ลำดับ" นำหน้าด้วย จึงข้ามช่องแรกที่เป็นเลขสั้น ๆ
  function applyPaste() {
    const rows = paste.split(/\r?\n/).map(line => line.split(/\t|\s{2,}|,/).map(c => c.trim()).filter(c => c !== '')).filter(cols => cols.length > 0);
    const next = [];
    for (const cols of rows) {
      let cells = cols;
      // ช่องแรกเป็นเลขลำดับสั้น ๆ (1, 2, 3...) และยังมีช่องอื่นต่อ = คอลัมน์ "ลำดับ" ตัดทิ้ง
      if (cells.length > 1 && /^\d{1,3}$/.test(cells[0])) cells = cells.slice(1);
      const machineNo = digitsOnly(cells[0]);
      if (!machineNo) continue;
      next.push({
        key: Math.random().toString(36).slice(2),
        machineNo,
        productionNo: digitsOnly(cells[1] || '')
      });
    }
    if (next.length === 0) {
      setError('อ่านหมายเลขเครื่องจากข้อความที่วางไม่ได้');
      return;
    }
    // ทับของเดิมเฉพาะแถวที่ยังไม่ได้กรอก คนที่พิมพ์ไปแล้วบางส่วนจะได้ไม่เสียของ
    setUnits(list => [...list.filter(u => digitsOnly(u.machineNo) !== ''), ...next]);
    setPaste('');
    setPasteOpen(false);
    setError('');
  }

  const submit = async e => {
    e.preventDefault();
    setError('');
    setClashes([]);
    setTried(true);
    if (Object.keys(errors).length > 0) return;
    setSaving(true);
    try {
      const res = await createImportLicenseManual({
        ...head,
        licenseNo: head.licenseNo.trim(),
        units: filled.map(u => ({
          machineNo: digitsOnly(u.machineNo),
          productionNo: digitsOnly(u.productionNo)
        }))
      });
      toastSuccess(res?.message || 'เพิ่มบัญชีใบอนุญาตนำเข้าแล้ว');
      onSaved();
    } catch (err) {
      const list = err?.data?.clashes;
      setClashes(Array.isArray(list) ? list : []);
      setError(err?.message || 'บันทึกไม่สำเร็จ');
    } finally {
      setSaving(false);
    }
  };

  return <ModalShell title="เพิ่มบัญชีใบอนุญาตนำเข้า" subtitle="Add Import License" icon={<DocumentTextIcon className="size-7" />} onClose={onClose} wide>
      <form className="elp-form ail-form" onSubmit={submit}>
        {/* ---- ส่วนหัว: ค่าที่ใช้ร่วมกันทุกเครื่องในล็อต ----
            ตรงกับคอลัมน์ที่ซ้ำกันทุกแถวในไฟล์บัญชี กรอกครั้งเดียวพอ */}
        <section className="ail-sec">
          <h4 className="ail-sec-head">
            <span className="ail-sec-icon"><DocumentTextIcon className="size-5" /></span>
            <span className="ail-sec-th">ข้อมูลใบอนุญาตนำเข้า</span>
          </h4>

          <div className="ail-grid">
            <Field label="เลขที่ใบอนุญาตนำเข้า" required error={shown.licenseNo}>
              <input className="elp-input" value={head.licenseNo} onChange={e => set('licenseNo', e.target.value)} maxLength={50} autoFocus />
            </Field>
            <Field label="วันที่ออกใบอนุญาต" required error={shown.issueDate}>
              <DatePickerField value={head.issueDate} onChange={v => set('issueDate', v)} placeholder="เลือกวันที่" />
            </Field>

            <Field label="PART NO." required error={shown.partNo}>
              <input className="elp-input" value={head.partNo} onChange={e => set('partNo', e.target.value)} maxLength={60} />
            </Field>
            <Field label="ตราอักษร" required error={shown.brand}>
              <input className="elp-input" value={head.brand} onChange={e => set('brand', e.target.value)} maxLength={100} />
            </Field>

            <Field label="แบบ / รุ่น" required error={shown.model}>
              <input className="elp-input" value={head.model} onChange={e => set('model', e.target.value)} maxLength={50} />
            </Field>
            <Field label="เลขอินวอยซ์นำเข้า" required error={shown.invoiceNo}>
              <input className="elp-input" value={head.invoiceNo} onChange={e => set('invoiceNo', e.target.value)} maxLength={50} />
            </Field>

            <Field label="เลขใบขนสินค้าขาเข้า" required error={shown.declarationNo} wide>
              <input className="elp-input" value={head.declarationNo} onChange={e => set('declarationNo', e.target.value)} maxLength={50} />
            </Field>

            {/* ประเทศปลายทางอยู่ในส่วนข้อมูลใบนำเข้า ไม่ได้อยู่กับใบนำออกแล้ว
                เพราะมันเป็นของตัวเครื่อง — WH สแกนจ่ายกล่องแล้วเทียบประเทศของเครื่อง
                กับแผน PCP ไม่ได้รอให้มีใบนำออกก่อน */}
            <Field label="ส่งออกไปประเทศ" required error={shown.exportCountry} wide>
              <div className="ail-dest">
                <SelectField value={destOther ? DEST_OTHER : head.exportCountry} onChange={v => {
                if (v === DEST_OTHER) {
                  setDestOther(true);
                  set('exportCountry', '');
                  return;
                }
                setDestOther(false);
                set('exportCountry', v);
              }} options={countryOptions} searchable searchPlaceholder="พิมพ์ชื่อปลายทาง..." />

                {/* ช่องพิมพ์เองโผล่มาใต้รายการ ไม่ได้วางคู่กัน
                    เพราะมันเป็นผลของตัวเลือกด้านบน ไม่ใช่ช่องที่ต้องกรอกคู่กันทั้งสองช่อง */}
                {destOther && <input className="elp-input" value={head.exportCountry} onChange={e => set('exportCountry', e.target.value)} maxLength={100} autoFocus />}
              </div>
            </Field>
          </div>
        </section>

        {/* ---- รายการเครื่อง ----
            ส่วนเดียวที่ต่างกันรายแถว จึงเป็นส่วนเดียวที่ต้องกรอกซ้ำ */}
        <section className="ail-sec">
          <h4 className="ail-sec-head">
            <span className="ail-sec-icon"><CubeIcon className="size-5" /></span>
            <span className="ail-sec-th">รายการเครื่อง</span>
            <span className="ail-sec-count">{filled.length} เครื่อง</span>
          </h4>

          <div className="ail-units">
            <div className="ail-unit-head">
              <span>#</span>
              <span>หมายเลขเครื่อง <span className="elp-req">*</span></span>
              <span>หมายเลขการผลิต <span className="elp-req">*</span></span>
              <span />
            </div>

            {units.map((u, i) => {
            const key = digitsOnly(u.machineNo);
            const dup = key !== '' && dupKeys.has(key);
            // ขาดหมายเลขการผลิต — ขึ้นหลังกดบันทึกแล้วเท่านั้น
            // ขึ้นตั้งแต่พิมพ์เลขเครื่องเสร็จ จะเป็นแดงไล่ตามนิ้วทุกแถวที่ยังพิมพ์ไม่จบ
            const noProd = tried && missingProd.has(u.key);
            return <div className={'ail-unit' + (dup ? ' is-dup' : '')} key={u.key}>
                  <span className="ail-unit-no">{i + 1}</span>
                  <input className="elp-input" value={u.machineNo} onChange={e => updateUnit(u.key, 'machineNo', e.target.value)} maxLength={30} inputMode="numeric" />
                  <input className={'elp-input' + (noProd ? ' is-missing' : '')} value={u.productionNo} onChange={e => updateUnit(u.key, 'productionNo', e.target.value)} maxLength={30} inputMode="numeric" />
                  <button type="button" className="ail-unit-del" onClick={() => removeUnit(u.key)} title="ลบแถวนี้" aria-label={`ลบแถวที่ ${i + 1}`}>
                    <TrashIcon className="size-4" />
                  </button>
                </div>;
          })}

            <div className="ail-unit-tools">
              <button type="button" className="ail-btn-ghost" onClick={() => setUnits(l => [...l, BLANK_UNIT()])}>
                <PlusIcon className="size-4" /> เพิ่มแถว
              </button>
              <button type="button" className="ail-btn-ghost" onClick={() => setPasteOpen(v => !v)}>
                <ClipboardDocumentListIcon className="size-4" /> วางข้อความ
              </button>
            </div>

            {/* วางยกชุด — ยังเปิดไฟล์อยู่แล้วก็คัดลอกสองคอลัมน์มาวางทีเดียว
                เร็วกว่าพิมพ์ทีละเครื่อง และไม่พิมพ์ผิดด้วย */}
            {pasteOpen && <div className="ail-paste">
                <label className="elp-label" htmlFor="ail-paste">
                  วางข้อความหรือกรอก (หมายเลขเครื่อง หมายเลขการผลิต)
                </label>
                <textarea id="ail-paste" className="elp-input elp-textarea" rows={5} value={paste} onChange={e => setPaste(e.target.value)} placeholder={'878270000101\t300234031527390\n878270000102\t300234031527360'} />
                <div className="ail-paste-actions">
                  <button type="button" className="ail-btn-ghost" onClick={() => {
                setPasteOpen(false);
                setPaste('');
              }}>
                    ยกเลิก
                  </button>
                  <button type="button" className="wh-issue-btn" onClick={applyPaste} disabled={!paste.trim()}>
                    เพิ่มเข้ารายการ
                  </button>
                </div>
              </div>}

            {shown.units && <span className="elp-row-error" role="alert">
                <ExclamationTriangleIcon className="size-4" />
                {shown.units}
              </span>}
          </div>
        </section>

        {error && <ErrorBox message={error} list={clashes} />}

        <div className="elp-modal-actions">
          <button type="button" className="elp-btn-cancel" onClick={onClose} disabled={saving}>
            <XMarkIcon className="size-5" /> ยกเลิก
          </button>
          <button type="submit" className="elp-btn-save" disabled={saving}>
            <CheckCircleIcon className="size-5" /> {saving ? 'กำลังบันทึก...' : `บันทึก ${filled.length} เครื่อง`}
          </button>
        </div>
      </form>
    </ModalShell>;
}

// ErrorBox = กล่องเตือนท้ายฟอร์ม
//
// มีรายการหมายเลขมาด้วยก็กางเป็นบรรทัดละตัว ไม่ได้ต่อกันเป็นย่อหน้าเดียว
//
// ล็อตหนึ่งชนกับของเดิมได้เป็นสิบตัว ต่อกันด้วยจุลภาคแล้วข้อความจะตัดคำกลางเลข
// จนอ่านไม่ออกว่ามีหมายเลขอะไรบ้าง ซึ่งเป็นสิ่งเดียวที่คนต้องการจากข้อความนี้
// (เอาไปไล่ลบออกจากรายการที่กรอกไว้)
//
// ใช้ฟอนต์ความกว้างคงที่ หลักของทุกเลขจะได้ตรงกัน กวาดตาหาตัวที่ต่างได้เร็ว
function ErrorBox({
  message,
  list
}) {
  // ข้อความจาก backend มีรายการต่อท้ายหลังเครื่องหมาย : อยู่แล้ว
  // ตัดทิ้งเมื่อมีรายการแยกมาให้ ไม่งั้นจะอ่านของเดิมซ้ำอีกรอบใต้หัวข้อ
  const head = list.length > 0 && message.includes(':') ? message.slice(0, message.indexOf(':') + 1) : message;
  // ไม่ใส่ไอคอนเอง .form-error มีวงกลมแดงมาให้แล้วผ่าน ::before
  // ใส่เพิ่มจะได้สองไอคอนติดกัน และต่างแบบกับกล่องเตือนอื่นทั้งระบบ
  return <div className="form-error elp-form-error ail-error" role="alert">
      <div className="ail-error-body">
        <span>{head}</span>
        {/* ใส่ลำดับไว้หน้าแต่ละบรรทัด ชนกันสิบกว่าตัวจะได้นับได้ว่ากี่ตัว
            และบอกกันรู้เรื่องว่า "ตัวที่ 7 ชน" โดยไม่ต้องอ่านเลขทั้งแถว

            ความกว้างของเลขลำดับคิดจากจำนวนหลักของรายการทั้งหมด
            ไม่ได้ตั้งค่าตายตัว ไม่งั้นพอเกินสิบตัว "10." จะดันบรรทัดนั้นเกินมา
            หลักของหมายเลขเครื่องก็จะเลื่อนไม่ตรงกับบรรทัดอื่น */}
        {list.length > 0 && <ol className="ail-error-list" style={{
        '--ail-no-w': `${String(list.length).length}ch`
      }}>
            {/* เขียนเป็นข้อความบรรทัดเดียว ไม่ได้แบ่งเป็นคอลัมน์
                ระยะห่างจึงเป็นเคาะวรรคปกติเท่ากันหมดทุกช่อง ไม่มีช่องไหนถ่างกว่าเพื่อน */}
            {list.map(v => <li key={v.machineNo}>
                {v.licenseNo ? `${v.machineNo} อยู่ในใบ ${v.licenseNo}` : v.machineNo}
              </li>)}
          </ol>}
      </div>
    </div>;
}

// Field = ช่องกรอกหนึ่งช่องพร้อมหัวข้อและข้อความเตือนของตัวเอง
//
// ข้อความเตือนอยู่ใต้ช่องของตัวเอง ไม่ได้กองรวมท้ายฟอร์ม
// ฟอร์มนี้ยาวกว่าหนึ่งหน้าจอ ข้อความท้ายฟอร์มจึงอยู่คนละที่กับช่องที่ต้องแก้
function Field({
  label,
  required,
  error,
  wide,
  children
}) {
  return <div className={'ail-field' + (wide ? ' is-wide' : '') + (error ? ' is-invalid' : '')}>
      <label className="elp-label">
        {label} {required && <span className="elp-req">*</span>}
      </label>
      {children}
      {error && <span className="elp-row-error" role="alert">
          <ExclamationTriangleIcon className="size-4" />
          {error}
        </span>}
    </div>;
}
