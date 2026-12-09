import { useEffect, useMemo, useState } from 'react';
import DatePickerField from './DatePickerField.jsx';
import { updateITControllerDeduction } from '../api/itController.js';
import { toastError, toastSuccess } from '../lib/toast.js';
import PasteSerialsBox from './PasteSerialsBox.jsx';
import { ClipboardDocumentListIcon, CubeIcon, DocumentTextIcon, PencilSquareIcon, PlusIcon, TrashIcon, XMarkIcon } from './icons.jsx';

// ---------------------------------------------------------------------------
// แก้ไขรายการที่ตัดสต็อกไปแล้ว
//
// ของเดิมบันทึกแล้วแก้ไม่ได้ ทำได้อย่างเดียวคือกดยกเลิกรายการแล้วบันทึกใหม่ทั้งใบ
// พิมพ์เลขที่ Invoice ผิดตัวเดียวก็ต้องไล่พิมพ์หมายเลขเครื่องทั้งชุดใหม่
// และประวัติเดิมหายไปจากระบบทั้งที่ของออกไปจริงแล้ว
//
// กล่องนี้แก้ได้ 4 ช่องที่คนพิมพ์ผิดได้จริง: เลขที่ Invoice · วันที่ Invoice ·
// จำนวนที่ใช้ · หมายเลขเครื่อง (รวมหมายเหตุ)
//
// ย้ายรายการไปใบอื่นทำที่นี่ไม่ได้ ต้องยกเลิกแล้วบันทึกใหม่ เพราะเป็นการคืนยอด
// ใบหนึ่งไปตัดอีกใบ ซึ่งคนละเรื่องกับการแก้คำที่พิมพ์ผิด
//
// จำนวนคิดกติกาเดียวกับฟอร์มตัดสต็อก และเดียวกับที่ backend บันทึกจริง:
// กรอกหมายเลขเครื่องไว้ จำนวนเดินตามจำนวนแถวที่กรอกเสมอ ช่องจำนวนจึงอ่านอย่างเดียว
// ไม่กรอกเลย ถึงใช้ตัวเลขที่พิมพ์เอง
// ---------------------------------------------------------------------------

const DASH = '—';

const codeKey = v => String(v ?? '').toUpperCase().replace(/[^A-Z0-9]/g, '');

// หมายเลขเครื่องที่บันทึกไว้ของรายการนี้
// แถวเก่าที่บันทึกก่อนระบบเก็บหมายเลขเครื่องจะว่าง ต้องเผื่อไว้
export function deductionUnits(h) {
  try {
    const list = JSON.parse(h?.UnitsJSON || '[]');
    return Array.isArray(list) ? list.filter(Boolean) : [];
  } catch {
    return [];
  }
}

// วันที่จาก API เป็น ISO — ช่องเลือกวันที่ใช้ YYYY-MM-DD
function ymd(value) {
  if (!value) return '';
  const d = new Date(value);
  if (Number.isNaN(d.getTime())) return '';
  const p = n => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`;
}

const blankUnit = () => ({
  key: Math.random().toString(36).slice(2),
  machineNo: ''
});

function unitRows(list) {
  if (!list || list.length === 0) return [blankUnit()];
  return list.map(no => ({ ...blankUnit(), machineNo: no }));
}

export default function EditDeductionModal({
  row,
  remain = 0,
  onClose,
  onSaved
}) {
  const original = useMemo(() => deductionUnits(row), [row]);

  const [invoiceNo, setInvoiceNo] = useState(row?.InvoiceNo || '');
  const [invoiceDate, setInvoiceDate] = useState(ymd(row?.InvoiceDate));
  const [manualQty, setManualQty] = useState(String(row?.Qty ?? 1));
  const [remark, setRemark] = useState(row?.Remark || '');
  const [units, setUnits] = useState(() => unitRows(original));
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');
  // กล่องวางยกชุดกางอยู่ในฟอร์ม ไม่ใช่ popup — แบบเดียวกับฟอร์มเพิ่มใบอนุญาตนำเข้า
  const [pasteOpen, setPasteOpen] = useState(false);

  useEffect(() => {
    const onKey = e => {
      if (e.key === 'Escape' && !saving) onClose?.();
    };
    document.addEventListener('keydown', onKey);
    return () => document.removeEventListener('keydown', onKey);
  }, [onClose, saving]);

  function updateUnit(key, value) {
    setUnits(list => list.map(u => u.key === key ? { ...u, machineNo: value } : u));
  }

  function removeUnit(key) {
    setUnits(list => list.length <= 1 ? [blankUnit()] : list.filter(u => u.key !== key));
  }

  // วางหมายเลขเครื่องทีเดียวหลายตัว — เติมต่อท้าย ไม่ล้างของเดิม ตัดเลขซ้ำออกให้
  function pasteUnits(list) {
    if (!list || list.length === 0) return;
    setPasteOpen(false);
    setUnits(cur => {
      const have = new Set(cur.map(u => codeKey(u.machineNo)).filter(Boolean));
      const fresh = list.filter(no => {
        const k = codeKey(no);
        if (!k || have.has(k)) return false;
        have.add(k);
        return true;
      });
      if (fresh.length === 0) return cur;

      const out = cur.map(u => ({ ...u }));
      let at = 0;
      for (const u of out) {
        if (at >= fresh.length) break;
        if (u.machineNo.trim() === '') u.machineNo = fresh[at++];
      }
      for (; at < fresh.length; at++) out.push({ ...blankUnit(), machineNo: fresh[at] });
      return out;
    });
  }

  const filledUnits = useMemo(() => units.map(u => u.machineNo.trim()).filter(Boolean), [units]);

  // หมายเลขซ้ำกันเองในรายการ — บอกตอนพิมพ์ ไม่ใช่ให้ปลายทางปัดกลับมาทีหลัง
  const dupKeys = useMemo(() => {
    const count = new Map();
    for (const no of filledUnits) {
      const k = codeKey(no);
      if (k) count.set(k, (count.get(k) || 0) + 1);
    }
    return new Set([...count.entries()].filter(([, n]) => n > 1).map(([k]) => k));
  }, [filledUnits]);

  const qtyNum = filledUnits.length > 0 ? filledUnits.length : Number(manualQty) || 0;

  // เพิ่มจำนวนได้ไม่เกิน "ยอดที่เหลืออยู่ + จำนวนเดิมของรายการนี้"
  // เพราะยอดเดิมของรายการนี้จะถูกคืนกลับไปก่อนแล้วหักใหม่
  const maxQty = (Number(remain) || 0) + (Number(row?.Qty) || 0);
  const overRemain = qtyNum > maxQty;

  // ไม่มีอะไรเปลี่ยน ก็ไม่ต้องยิง API
  const dirty = useMemo(() => {
    if ((invoiceNo || '').trim() !== (row?.InvoiceNo || '')) return true;
    if (invoiceDate !== ymd(row?.InvoiceDate)) return true;
    if ((remark || '').trim() !== (row?.Remark || '')) return true;
    if (qtyNum !== (Number(row?.Qty) || 0)) return true;
    if (filledUnits.length !== original.length) return true;
    return filledUnits.some((no, i) => codeKey(no) !== codeKey(original[i]));
  }, [invoiceNo, invoiceDate, remark, qtyNum, filledUnits, original, row]);

  const submit = async e => {
    e.preventDefault();
    setError('');
    if (!invoiceNo.trim()) return setError('กรุณากรอกเลขที่ Invoice');
    if (!invoiceDate) return setError('กรุณาเลือกวันที่ Invoice');
    if (dupKeys.size > 0) return setError(`หมายเลขเครื่องซ้ำกันเองในรายการ: ${[...dupKeys].join(', ')}`);
    if (qtyNum <= 0) return setError('กรุณาระบุจำนวนที่ใช้ หรือกรอกหมายเลขเครื่อง IT Controller');
    if (overRemain) return setError(`แก้เป็น ${qtyNum} เครื่อง แต่ใบนี้ตัดได้มากสุด ${maxQty} เครื่อง`);

    setSaving(true);
    try {
      const res = await updateITControllerDeduction(row.ID, {
        invoiceNo: invoiceNo.trim(),
        invoiceDate,
        qty: qtyNum,
        units: filledUnits,
        remark: remark.trim()
      });
      toastSuccess(res?.message || 'แก้ไขรายการแล้ว');
      await onSaved?.();
      onClose?.();
    } catch (err) {
      setError(err?.message || 'แก้ไขไม่สำเร็จ');
      toastError(err?.message || 'แก้ไขไม่สำเร็จ');
    } finally {
      setSaving(false);
    }
  };

  if (!row) return null;

  return <div className="elp-overlay" role="dialog" aria-modal="true" aria-label="แก้ไขรายการตัดสต็อก">
      <button type="button" className="elp-overlay-backdrop" aria-label="ปิด" onClick={() => !saving && onClose?.()} />
      <div className="elp-modal elp-modal-wide">
        <header className="elp-modal-head">
          <span className="elp-modal-head-icon"><PencilSquareIcon className="size-7" /></span>
          <span className="elp-modal-head-text">
            <span className="elp-modal-head-th">แก้ไขรายการตัดสต็อก</span>
            <span className="elp-modal-head-en">Edit Stock Deduction</span>
          </span>
          <button type="button" className="elp-modal-close" onClick={() => !saving && onClose?.()} aria-label="ปิด">
            <XMarkIcon className="size-6" />
          </button>
        </header>

        <div className="elp-modal-body">
          <form className="elp-form sic-form" onSubmit={submit}>
            {/* ใบที่รายการนี้ตัดอยู่ แสดงให้ดูเฉย ๆ — ย้ายไปใบอื่นต้องยกเลิกแล้วบันทึกใหม่ */}
            <div className="sic-deduct-on">
              <span className="sic-deduct-on-item">
                <span className="sic-deduct-on-label">ใบอนุญาตนำออก</span>
                <span className="sic-deduct-on-value">{row.ExportLicenseNo || DASH}</span>
              </span>
              <span className="sic-deduct-on-item">
                <span className="sic-deduct-on-label">ใบอนุญาตนำเข้า</span>
                <span className="sic-deduct-on-value">{row.ImportLicenseNo || DASH}</span>
              </span>
              <span className="sic-deduct-on-item sic-deduct-on-num">
                <span className="sic-deduct-on-label">จำนวนเดิม</span>
                <span className="sic-deduct-on-value">{row.Qty} เครื่อง</span>
              </span>
              <span className="sic-deduct-on-item sic-deduct-on-num">
                <span className="sic-deduct-on-label">ตัดได้มากสุด</span>
                <span className="sic-deduct-on-value">{maxQty} เครื่อง</span>
              </span>
            </div>

            <FormSection th="ข้อมูลการใช้งาน (Invoice)" en="Invoice Information" icon={<DocumentTextIcon className="size-5" />}>
              <div className="sic-inv-row">
                <div className="elp-field">
                  <label className="elp-label" htmlFor="edit-deduct-inv">
                    เลขที่ Invoice <span className="elp-req">*</span>
                  </label>
                  <input id="edit-deduct-inv" type="text" className="elp-input" value={invoiceNo} onChange={e => setInvoiceNo(e.target.value)} maxLength={60} autoFocus />
                </div>
                <div className="elp-field">
                  <label className="elp-label">
                    วันที่ Invoice <span className="elp-req">*</span>
                  </label>
                  <DatePickerField value={invoiceDate} onChange={setInvoiceDate} placeholder="เลือกวันที่" />
                </div>
                <div className="elp-field">
                  <label className="elp-label" htmlFor="edit-deduct-qty">
                    จำนวนที่ใช้ <span className="elp-req">*</span>
                  </label>
                  {/* กรอกหมายเลขเครื่องไว้ด้านล่าง จำนวนเดินตามจำนวนแถวที่กรอกเสมอ
                      ให้พิมพ์ทับได้เมื่อไหร่ จำนวนกับรายการเครื่องจะหลุดจากกันทันที */}
                  <input id="edit-deduct-qty" type="text" inputMode="numeric" className={'elp-input' + (overRemain ? ' is-over' : '')} value={filledUnits.length > 0 ? qtyNum : manualQty} readOnly={filledUnits.length > 0} onChange={e => setManualQty(e.target.value.replace(/[^0-9]/g, ''))} />
                </div>
              </div>

              {overRemain && <div className="sic-inv-note">
                  <span className="sic-inv-bad">แก้เป็น {qtyNum} เครื่อง แต่ใบนี้ตัดได้มากสุด {maxQty} เครื่อง</span>
                </div>}
            </FormSection>

            <FormSection th="รายการเครื่อง" en="IT Controller Serial Numbers (optional)" icon={<CubeIcon className="size-5" />}>
              <div className="sic-munits">
                <div className="sic-munit-head">
                  <span>#</span>
                  <span>หมายเลขเครื่อง</span>
                  <span />
                </div>

                {units.map((u, i) => {
                  const dup = codeKey(u.machineNo) !== '' && dupKeys.has(codeKey(u.machineNo));
                  return <div className={'sic-munit' + (dup ? ' is-dup' : '')} key={u.key}>
                      <span className="sic-munit-no">{i + 1}</span>
                      <input className="elp-input" value={u.machineNo} onChange={e => updateUnit(u.key, e.target.value)} maxLength={60} placeholder="กรอกหมายเลขเครื่อง" />
                      <button type="button" className="sic-munit-del" onClick={() => removeUnit(u.key)} title="ลบแถวนี้" aria-label={`ลบแถวที่ ${i + 1}`}>
                        <TrashIcon className="size-4" />
                      </button>
                    </div>;
                })}

                <div className="sic-munit-tools">
                  <button type="button" className="ail-btn-ghost" onClick={() => setUnits(l => [...l, blankUnit()])}>
                    <PlusIcon className="size-4" /> เพิ่มแถว
                  </button>
                  <button type="button" className="ail-btn-ghost" onClick={() => setPasteOpen(v => !v)}>
                    <ClipboardDocumentListIcon className="size-4" /> วางข้อความ
                  </button>
                  {filledUnits.length > 0 && <button type="button" className="ail-btn-ghost sic-munit-clear" onClick={() => setUnits([blankUnit()])}>
                      <TrashIcon className="size-4" /> ล้างรายการ
                    </button>}
                  <span className="sic-munit-total">กรอกแล้ว {filledUnits.length} เครื่อง</span>
                </div>

                <PasteSerialsBox open={pasteOpen} id="edit-deduct-paste" onCancel={() => setPasteOpen(false)} onApply={pasteUnits} />
              </div>
            </FormSection>

            <div className="elp-field sic-remark sic-remark-loose">
              <label className="elp-label" htmlFor="edit-deduct-remark">หมายเหตุ</label>
              <textarea id="edit-deduct-remark" className="elp-input elp-textarea" value={remark} onChange={e => setRemark(e.target.value)} rows={2} maxLength={500} />
            </div>

            {error && <p className="form-error elp-form-error" role="alert">{error}</p>}

            <div className="elp-modal-actions">
              <button type="button" className="elp-btn-cancel" onClick={() => onClose?.()} disabled={saving}>
                <XMarkIcon className="size-5" /> ยกเลิก
              </button>
              <button type="submit" className="elp-btn-save" disabled={saving || !dirty || qtyNum <= 0 || overRemain || !invoiceNo.trim()}>
                <PencilSquareIcon className="size-5" /> {saving ? 'กำลังบันทึก...' : 'บันทึกการแก้ไข'}
              </button>
            </div>
          </form>
        </div>
      </div>
    </div>;
}

// หัวข้อย่อยในฟอร์ม ใช้ชุดเดียวกับฟอร์มตัดสต็อก
function FormSection({
  th,
  en,
  icon,
  children
}) {
  return <section className="sic-section">
      <h4 className="sic-section-head">
        <span className="sic-section-icon">{icon}</span>
        <span className="sic-section-text">
          <span className="sic-section-th">{th}</span>
          <span className="sic-section-en">{en}</span>
        </span>
      </h4>
      <div className="sic-section-body">{children}</div>
    </section>;
}
