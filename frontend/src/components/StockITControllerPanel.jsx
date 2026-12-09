import { Fragment, useCallback, useEffect, useMemo, useState } from 'react';
import SelectField from './Selectfield.jsx';
import DatePickerField from './DatePickerField.jsx';
import CountryTag from './CountryFlag.jsx';
import EditDeductionModal, { deductionUnits } from './EditDeductionModal.jsx';
import PasteSerialsBox from './PasteSerialsBox.jsx';
import { getITControllerStock, getITControllerUnits, getITControllerDeductions, createITControllerDeduction, deleteITControllerDeduction, exportITControllerStock } from '../api/itController.js';
import { countryLabel, countryKey } from '../api/licenseOverview.js';
import { formatThaiDate } from '../lib/licenseExpiry.js';
import { confirmDelete, toastError, toastSuccess } from '../lib/toast.js';
import { ArrowDownTrayIcon, ArrowPathIcon, ClipboardDocumentListIcon, ClockIcon, CubeIcon, DocumentTextIcon, EyeIcon, FunnelIcon, GlobeAltIcon, MagnifyingGlassIcon, PencilSquareIcon, PlusIcon, RectangleStackIcon, Squares2X2Icon, TrashIcon, XMarkIcon } from './icons.jsx';

// ---------------------------------------------------------------------------
// Stock IT Controller
//
// ยอดคงเหลือไม่ได้เก็บแยกตาราง แต่เป็นยอดชุดเดียวกับแท็บใบอนุญาตนำออก
// (STOCK = จำนวนเริ่มต้น, REMAIN = คงเหลือ) สองหน้าจึงโชว์ยอดตรงกันเสมอ
//
// การตัดสต็อกทำที่นี่ที่เดียว และต้องมี Invoice กำกับทุกครั้ง
// ถ้าให้พิมพ์ยอดคงเหลือทับตรง ๆ ได้ จะไม่มีใครตอบได้ว่ายอดที่หายไปไปไหน
// ---------------------------------------------------------------------------

const DASH = '—';
const ALL = '__all__';

const STATUS_LOOK = {
  OK: { cls: 'sic-badge-ok', text: 'ปกติ' },
  LOW: { cls: 'sic-badge-low', text: 'ใกล้หมด' },
  OUT: { cls: 'sic-badge-out', text: 'หมดแล้ว' }
};

const STATUS_OPTIONS = [{
  value: ALL,
  label: 'ทั้งหมด'
}, {
  value: 'OK',
  label: 'ปกติ'
}, {
  value: 'LOW',
  label: 'ใกล้หมด'
}, {
  value: 'OUT',
  label: 'หมดแล้ว'
}];

const PAGE_OPTIONS = [10, 25, 50, 100].map(n => ({
  value: String(n),
  label: String(n)
}));

function StockBadge({
  status
}) {
  const look = STATUS_LOOK[status] || STATUS_LOOK.OK;
  return <span className={`sic-badge ${look.cls}`}>
      <span className="sic-badge-dot" />
      {look.text}
    </span>;
}

// ymd: วันที่จาก API เป็น ISO — ช่องเลือกวันที่ใช้ YYYY-MM-DD
function ymd(value) {
  if (!value) return '';
  const d = new Date(value);
  if (Number.isNaN(d.getTime())) return '';
  const p = n => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`;
}

// chainIdsOf: id ของทุกใบในสายเดียวกัน (ใบแรก + ทุกครั้งที่ต่ออายุ)
//
// ตารางนี้แสดงใบล่าสุดของแต่ละสายใบเดียว แต่ประวัติการตัดสต็อกผูกกับ "ใบที่ถูกตัด"
// ของที่ตัดไปก่อนต่ออายุจึงผูกกับใบเก่า ไม่ใช่ใบที่แสดงอยู่
//
// ของเดิมกรองประวัติด้วย id ของใบที่แสดงใบเดียว ใบที่ต่ออายุไปแล้วจึงไม่เห็น
// ประวัติการตัดของตัวเองเลย จะย้อนไปแก้หรือยกเลิกรายการเหล่านั้นก็ทำไม่ได้
//
// แถวเก่าที่ API ยังไม่ส่ง chainIds มาจะถอยไปใช้ id ของใบนั้นเหมือนเดิม
const chainIdsOf = r => Array.isArray(r?.chainIds) && r.chainIds.length > 0 ? r.chainIds : [r?.id];

// stamp: วันที่พร้อมเวลา สำหรับคอลัมน์ "วันที่บันทึก" ซึ่งเวลาสำคัญพอ ๆ กับวัน
function stamp(value) {
  if (!value) return DASH;
  const d = new Date(value);
  if (Number.isNaN(d.getTime())) return DASH;
  const p = n => String(n).padStart(2, '0');
  return `${formatThaiDate(value)} ${p(d.getHours())}:${p(d.getMinutes())}`;
}

export default function StockITControllerPanel() {
  const [rows, setRows] = useState([]);
  const [summary, setSummary] = useState({
    total: 0,
    used: 0,
    remain: 0
  });
  const [history, setHistory] = useState([]);
  const [loading, setLoading] = useState(false);
  const [loadError, setLoadError] = useState('');
  const [exporting, setExporting] = useState(false);

  const [keyword, setKeyword] = useState('');
  const [country, setCountry] = useState(ALL);
  const [status, setStatus] = useState(ALL);
  const [importLic, setImportLic] = useState(ALL);
  const [perPage, setPerPage] = useState('10');

  const [deductTarget, setDeductTarget] = useState(null);
  const [detailTarget, setDetailTarget] = useState(null);
  // รายการตัดสต็อกที่กำลังแก้ไข — เก็บยอดคงเหลือของใบนั้นไปด้วย
  // เพราะกล่องแก้ไขต้องรู้ว่าเพิ่มจำนวนได้ถึงเท่าไหร่
  const [editTarget, setEditTarget] = useState(null);
  const load = useCallback(async () => {
    setLoading(true);
    setLoadError('');
    try {
      const [stock, hist] = await Promise.all([getITControllerStock(), getITControllerDeductions()]);
      setRows(Array.isArray(stock?.rows) ? stock.rows : []);
      setSummary(stock?.summary || {
        total: 0,
        used: 0,
        remain: 0
      });
      setHistory(Array.isArray(hist?.rows) ? hist.rows : []);
    } catch (err) {
      setLoadError(err?.message || 'โหลดข้อมูลไม่สำเร็จ');
    } finally {
      setLoading(false);
    }
  }, []);
  useEffect(() => {
    load();
  }, [load]);
  const countryOptions = useMemo(() => {
    const seen = new Map();
    for (const r of rows) {
      const k = countryKey(r.country);
      if (!k || seen.has(k)) continue;
      seen.set(k, countryLabel(k) || r.country);
    }
    return [{
      value: ALL,
      label: 'ทุกประเทศ'
    }, ...[...seen.entries()].sort((a, b) => a[1].localeCompare(b[1])).map(([value, label]) => ({
      value,
      label
    }))];
  }, [rows]);
  const importOptions = useMemo(() => {
    const seen = new Set();
    for (const r of rows) {
      const v = String(r.importLicenseNo || '').trim();
      if (v) seen.add(v);
    }
    return [{
      value: ALL,
      label: 'ทุกใบ'
    }, ...[...seen].sort().map(v => ({
      value: v,
      label: v
    }))];
  }, [rows]);
  const visible = useMemo(() => {
    const kw = keyword.trim().toUpperCase();
    return rows.filter(r => {
      if (country !== ALL && countryKey(r.country) !== country) return false;
      if (status !== ALL && r.status !== status) return false;
      if (importLic !== ALL && String(r.importLicenseNo || '').trim() !== importLic) return false;
      if (!kw) return true;
      return [r.itControllerNo, r.importLicenseNo, r.exportLicenseNo, r.country].some(v => String(v || '').toUpperCase().includes(kw));
    });
  }, [rows, keyword, country, status, importLic]);

  const shown = visible.slice(0, Number(perPage) || 10);
  const handleExport = useCallback(async () => {
    setExporting(true);
    try {
      await exportITControllerStock();
    } catch (err) {
      toastError(err?.message || 'ดาวน์โหลดไม่สำเร็จ');
    } finally {
      setExporting(false);
    }
  }, []);
  const undo = useCallback(async h => {
    const ok = await confirmDelete({
      title: `ยกเลิกการตัดสต็อก ${h.InvoiceNo || ''}`.trim(),
      confirmText: 'ยกเลิกรายการ'
    });
    if (!ok) return;
    try {
      await deleteITControllerDeduction(h.ID);
      toastSuccess('คืนยอดแล้ว');
      load();
    } catch (err) {
      toastError(err?.message || 'ยกเลิกไม่สำเร็จ');
    }
  }, [load]);
  return <div className="sic">
      <div className="sic-head">
        <div className="sic-head-title">
          <span className="sic-head-icon">
            <CubeIcon className="size-6" />
          </span>
          <span className="sic-head-text">
            <span className="sic-head-th">จัดการสต็อก</span>
            <span className="sic-head-en">บันทึกการใช้งาน IT Controller จาก Invoice</span>
          </span>
        </div>
        <div className="sic-head-actions">
          <button type="button" className="elp-btn-primary" onClick={() => setDeductTarget('pick')}>
            <PlusIcon className="size-5" /> บันทึกตัดสต็อก (Invoice)
          </button>
          <button type="button" className="elp-btn-ghost" onClick={handleExport} disabled={exporting}>
            <ArrowDownTrayIcon className="size-5" /> Export Excel
          </button>
        </div>
      </div>

      <div className="elp-filters">
        <div className="elp-search">
          <MagnifyingGlassIcon className="size-5 elp-search-icon" />
          <input type="text" className="elp-search-input" value={keyword} onChange={e => setKeyword(e.target.value)} placeholder="ค้นหา IT Controller, เลขใบอนุญาต, Invoice ..." aria-label="ค้นหา" />
        </div>
        <div className="elp-filter">
          <GlobeAltIcon className="size-5 elp-filter-icon" />
          <span className="elp-filter-label">ประเทศ :</span>
          <div className="elp-filter-select">
            <SelectField value={country} onChange={setCountry} options={countryOptions} />
          </div>
        </div>
        <div className="elp-filter">
          <FunnelIcon className="size-5 elp-filter-icon" />
          <span className="elp-filter-label">สถานะ :</span>
          <div className="elp-filter-select">
            <SelectField value={status} onChange={setStatus} options={STATUS_OPTIONS} />
          </div>
        </div>
        <div className="elp-filter">
          <DocumentTextIcon className="size-5 elp-filter-icon" />
          <span className="elp-filter-label">ใบอนุญาตนำเข้า :</span>
          <div className="elp-filter-select">
            <SelectField value={importLic} onChange={setImportLic} options={importOptions} />
          </div>
        </div>
        <button type="button" className="elp-btn-ghost elp-refresh" onClick={load} disabled={loading}>
          <ArrowPathIcon className="size-4" /> รีเฟรช
        </button>
      </div>

      {/* ยอดสรุปคิดจากข้อมูลทั้งหมด ไม่ใช่จากที่กรองอยู่
          คนอ่านยอดรวมต้องการยอดของทั้งคลัง ไม่ใช่ของสิ่งที่เห็นบนจอตอนนี้ */}
      <div className="sic-stats">
        <StatTile icon={<CubeIcon className="size-6" />} th="จำนวนทั้งหมด" en="Total Quantity" value={summary.total} tone="plain" />
        <StatTile icon={<Squares2X2Icon className="size-6" />} th="ใช้ไปแล้ว" en="Used Quantity" value={summary.used} tone="used" />
        <StatTile icon={<RectangleStackIcon className="size-6" />} th="คงเหลือปัจจุบัน" en="Current Balance" value={summary.remain} tone="remain" />
      </div>

      {loadError && <p className="form-error" role="alert">{loadError}</p>}

      <section className="sic-card">
        <div className="sic-card-head">
          <div className="sic-card-title">
            <span className="sic-card-icon">
              <RectangleStackIcon className="size-5" />
            </span>
            <span className="elp-head-text">
              <span className="sic-card-th">รายการคงเหลือ IT Controller</span>
              <span className="sic-card-en">IT Controller Stock List (Current Balance)</span>
            </span>
          </div>
          <PageSize value={perPage} onChange={setPerPage} />
        </div>

        <div className="elp-table-wrap sic-table-wrap">
          <table className="elp-table sic-table">
            <thead>
              <tr>
                <th className="elp-col-no">ลำดับ</th>
                <th>เลข IT Controller</th>
                <th>เลขใบอนุญาตนำเข้า</th>
                <th>เลขใบอนุญาตนำออก</th>
                <th>ประเทศ</th>
                <th className="elp-col-num">จำนวนเริ่มต้น</th>
                <th className="elp-col-num">ใช้ไปแล้ว</th>
                <th className="elp-col-num">คงเหลือ</th>
                <th>สถานะ</th>
                <th className="elp-col-act">ดำเนินการ</th>
              </tr>
            </thead>
            <tbody>
              {shown.length === 0 && <tr>
                  <td colSpan={10} className="elp-empty">
                    {loading ? 'กำลังโหลด...' : 'ยังไม่มีรายการที่ตรงกับเงื่อนไข'}
                  </td>
                </tr>}
              {shown.map((r, i) => <tr key={r.id}>
                  <td className="elp-col-no">{i + 1}</td>
                  <td><span className="elp-lic elp-lic-export">{r.itControllerNo || DASH}</span></td>
                  <td><span className="elp-lic elp-lic-import">{r.importLicenseNo || DASH}</span></td>
                  <td><span className="elp-lic elp-lic-import">{r.exportLicenseNo || DASH}</span></td>
                  <td className="elp-country"><CountryTag country={r.country} dash={DASH} /></td>
                  <td className="elp-col-num">{r.total}</td>
                  <td className="elp-col-num">{r.used}</td>
                  <td className="elp-col-num">
                    <span className={`elp-remain ${r.remain <= 0 ? 'elp-remain-out' : ''}`}>{r.remain}</span>
                  </td>
                  <td><StockBadge status={r.status} /></td>
                  <td className="elp-col-act">
                    <div className="elp-actions">
                      <button type="button" className="elp-btn-row" onClick={() => setDetailTarget(r)}>
                        <EyeIcon className="size-4" /> รายละเอียด
                      </button>
                      {/* ของหมดแล้วกดตัดไม่ได้ ไม่ใช่กดได้แล้วค่อยขึ้น error ทีหลัง */}
                      <button type="button" className="elp-btn-row elp-btn-row-key" disabled={r.remain <= 0} onClick={() => setDeductTarget(r)}>
                        <CubeIcon className="size-4" /> ตัดสต็อก
                      </button>
                    </div>
                  </td>
                </tr>)}
            </tbody>
          </table>
        </div>
      </section>

      {deductTarget && <DeductModal rows={rows} preset={deductTarget === 'pick' ? null : deductTarget} onClose={() => setDeductTarget(null)} onSaved={() => {
      setDeductTarget(null);
      load();
    }} />}

      {detailTarget && <StockDetailModal row={detailTarget} history={history.filter(h => chainIdsOf(detailTarget).includes(h.RenewalID))} onUndo={h => {
      setDetailTarget(null);
      undo(h);
    }} onEdit={h => {
      setEditTarget({
        row: h,
        remain: detailTarget.remain
      });
      setDetailTarget(null);
    }} onClose={() => setDetailTarget(null)} />}

      {/* แก้ไขรายการที่ตัดไปแล้ว — เลขที่/วันที่ Invoice, จำนวนที่ใช้, หมายเลขเครื่อง
          เผื่อกรณีพิมพ์ผิด ของเดิมต้องยกเลิกรายการแล้วบันทึกใหม่ทั้งใบ */}
      {editTarget && <EditDeductionModal row={editTarget.row} remain={editTarget.remain} onClose={() => setEditTarget(null)} onSaved={load} />}
    </div>;
}

function StatTile({
  icon,
  th,
  en,
  value,
  tone
}) {
  return <div className={`sic-stat sic-stat-${tone}`}>
      <span className="sic-stat-icon">{icon}</span>
      <span className="sic-stat-text">
        <span className="sic-stat-th">{th}</span>
        <span className="sic-stat-en">{en}</span>
      </span>
      <span className="sic-stat-value">
        {value}<span className="sic-stat-unit">เครื่อง</span>
      </span>
    </div>;
}

function PageSize({
  value,
  onChange
}) {
  return <div className="sic-pagesize">
      <span>แสดง</span>
      <div className="sic-pagesize-select">
        <SelectField value={value} onChange={onChange} options={PAGE_OPTIONS} />
      </div>
      <span>รายการต่อหน้า</span>
    </div>;
}

// ---------------------------------------------------------------------------
// ฟอร์มบันทึกการตัดสต็อก
//
// เลือกใบนำเข้าก่อน แล้วค่อยเลือกเลข IT Controller ที่อยู่ใต้ใบนั้น
// ประเทศไม่ให้เลือก เพราะมันผูกมากับใบที่เลือกอยู่แล้ว ถ้าให้เลือกได้
// คนจะเลือกประเทศที่ไม่ตรงกับใบ แล้วยอดจะไปตัดผิดสาย
//
// ยอดคงเหลือหลังตัดคำนวณให้ดูสดตอนพิมพ์ จะได้เห็นก่อนกดว่าจะเหลือเท่าไหร่
// ---------------------------------------------------------------------------

function DeductModal({
  rows,
  preset,
  onClose,
  onSaved
}) {
  const [importLic, setImportLic] = useState(preset?.importLicenseNo || '');
  const [invoiceNo, setInvoiceNo] = useState('');
  const [invoiceDate, setInvoiceDate] = useState(ymd(new Date().toISOString()));
  const [remark, setRemark] = useState('');
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');

  // เครื่องใต้ใบนำเข้าที่เลือก และเครื่องที่ติ๊กไว้
  const [units, setUnits] = useState([]);
  const [unitsLoading, setUnitsLoading] = useState(false);
  const [chosen, setChosen] = useState([]);
  const [unitQ, setUnitQ] = useState('');

  // จำนวนที่ตัด กรอกเองได้ (ใช้เมื่อไม่ได้ระบุหมายเลขเครื่องเลย)
  const [manualQty, setManualQty] = useState('1');
  // หมายเลขเครื่อง IT Controller พิมพ์เอง — ไม่บังคับ ไม่ต้องมาจากทะเบียนที่โหลดไว้
  const [manualUnitsText, setManualUnitsText] = useState('');
  // ใบอนุญาตนำออก/สายประเทศที่เลือกเอง เมื่อไม่ได้ติ๊กเครื่องจากทะเบียน
  const [manualBranchId, setManualBranchId] = useState('');
  // กล่องวางยกชุดกางอยู่ในฟอร์ม ไม่ใช่ popup — แบบเดียวกับฟอร์มเพิ่มใบอนุญาตนำเข้า
  const [pasteOpen, setPasteOpen] = useState(false);

  // ตัดได้เฉพาะใบที่ยังมีของ ใบที่หมดแล้วไม่ควรโผล่ให้เลือกตั้งแต่แรก
  const usable = useMemo(() => rows.filter(r => r.remain > 0), [rows]);
  const importOptions = useMemo(() => {
    const seen = new Set();
    for (const r of usable) {
      const v = String(r.importLicenseNo || '').trim();
      if (v) seen.add(v);
    }
    return [...seen].sort().map(v => ({
      value: v,
      label: v
    }));
  }, [usable]);
  // เลือกใบนำเข้าแล้วไปดึงรายชื่อเครื่องของใบนั้นมาเลย
  // รายชื่อมาจากทะเบียนที่อัปโหลดพร้อมบัญชีใบอนุญาตนำเข้า ไม่ใช่จากยอดคงเหลือ
  useEffect(() => {
    setChosen([]);
    setUnitQ('');
    if (!importLic) {
      setUnits([]);
      return;
    }
    let alive = true;
    setUnitsLoading(true);
    getITControllerUnits(importLic).then(res => {
      if (alive) setUnits(res?.rows || []);
    }).catch(() => {
      if (alive) setUnits([]);
    }).finally(() => {
      if (alive) setUnitsLoading(false);
    });
    return () => {
      alive = false;
    };
  }, [importLic]);

  const freeUnits = useMemo(() => units.filter(u => !u.used && u.renewalId), [units]);
  const shownUnits = useMemo(() => {
    const kw = unitQ.trim().toUpperCase();
    if (!kw) return units;
    return units.filter(u => String(u.machineNo || '').toUpperCase().includes(kw));
  }, [units, unitQ]);

  // หมายเลขเครื่อง IT Controller พิมพ์เอง — แยกด้วยจุลภาคหรือขึ้นบรรทัดใหม่ ตัดซ้ำตั้งแต่ตอนพิมพ์
  const manualUnitList = useMemo(() => {
    const seen = new Set();
    const out = [];
    for (const raw of manualUnitsText.split(/[\n,]+/)) {
      const v = raw.trim();
      if (!v || seen.has(v.toUpperCase())) continue;
      seen.add(v.toUpperCase());
      out.push(v);
    }
    return out;
  }, [manualUnitsText]);

  // รวมเครื่องที่ติ๊กจากทะเบียน + เครื่องที่พิมพ์เอง ไม่ซ้ำกัน
  const allUnits = useMemo(() => {
    const seen = new Set();
    const out = [];
    for (const v of [...chosen, ...manualUnitList]) {
      const key = v.toUpperCase();
      if (seen.has(key)) continue;
      seen.add(key);
      out.push(v);
    }
    return out;
  }, [chosen, manualUnitList]);

  // จำนวนที่ตัด: ถ้าระบุหมายเลขเครื่องไว้ (ติ๊กหรือพิมพ์เอง) อย่างน้อยหนึ่งตัว นับจากจำนวนนั้นเสมอ
  // ไม่งั้นใช้ตัวเลขที่กรอกเองในช่อง "จำนวนที่ตัด" — หมายเลขเครื่อง IT Controller จึงไม่บังคับ
  const qtyNum = allUnits.length > 0 ? allUnits.length : Number(manualQty) || 0;

  // ทุกเครื่องที่ติ๊กจากทะเบียนต้องอยู่สายประเทศเดียวกัน เพราะยอดถูกตัดจากใบนำออกใบเดียว
  // ถ้าปนสายกัน ยอดของอีกประเทศจะลดทั้งที่ของไม่ได้ออกไป
  // (หมายเลขที่พิมพ์เองไม่ได้ผูกกับทะเบียน จึงไม่มีสายประเทศให้ตรวจ)
  const chosenUnits = useMemo(() => units.filter(u => chosen.includes(u.machineNo)), [units, chosen]);
  const branchIds = useMemo(() => [...new Set(chosenUnits.map(u => u.renewalId).filter(Boolean))], [chosenUnits]);

  // ใบอนุญาตนำออก/สายประเทศที่จะตัด: มาจากเครื่องที่ติ๊กถ้าระบุไว้ ไม่งั้นต้องเลือกเอง
  // (เลือกเองจำเป็นเมื่อใบนำเข้านี้มีมากกว่าหนึ่งสาย และไม่ได้ติ๊กเครื่องจากทะเบียน)
  const branchRowsForImport = useMemo(() => usable.filter(r => String(r.importLicenseNo || '').trim() === importLic), [usable, importLic]);
  const presetActive = !!preset?.id && importLic === (preset.importLicenseNo || '');
  useEffect(() => {
    if (presetActive) {
      setManualBranchId(String(preset.id));
      return;
    }
    if (branchRowsForImport.length === 1) {
      setManualBranchId(String(branchRowsForImport[0].id));
      return;
    }
    setManualBranchId('');
  }, [importLic, presetActive, preset, branchRowsForImport]);

  const picked = useMemo(() => {
    if (branchIds.length === 1) return rows.find(r => r.id === branchIds[0]) || null;
    if (branchIds.length > 1) return null;
    if (!manualBranchId) return null;
    return rows.find(r => String(r.id) === manualBranchId) || null;
  }, [rows, branchIds, manualBranchId]);
  // เลือกใบนำออก/ประเทศเอง เฉพาะตอนไม่ได้ติ๊กเครื่องจากทะเบียน และใบนำเข้านี้มีมากกว่าหนึ่งสาย
  const showBranchPicker = branchIds.length === 0 && !presetActive && branchRowsForImport.length > 1;
  const overRemain = picked ? qtyNum > picked.remain : false;
  const valid = qtyNum > 0 && branchIds.length <= 1 && !!picked && !overRemain;

  // วางหมายเลขเครื่องทีเดียวหลายตัวลงในช่องพิมพ์เอง — เติมต่อท้าย ไม่ล้างของเดิม
  // เลขที่มีอยู่แล้ว (ทั้งที่พิมพ์ไว้และที่ติ๊กจากทะเบียน) ข้ามไป ไม่ซ้ำ
  function pasteManualUnits(list) {
    if (!list || list.length === 0) return;
    setPasteOpen(false);
    const have = new Set([...manualUnitList, ...chosen].map(v => v.trim().toUpperCase()).filter(Boolean));
    const fresh = list.filter(no => {
      const k = no.trim().toUpperCase();
      if (!k || have.has(k)) return false;
      have.add(k);
      return true;
    });
    if (fresh.length === 0) return;
    setManualUnitsText(cur => {
      const head = cur.replace(/[\s,]+$/, '');
      return head ? head + '\n' + fresh.join('\n') : fresh.join('\n');
    });
  }

  function toggleUnit(u) {
    if (u.used || !u.renewalId) return;
    setChosen(list => list.includes(u.machineNo) ? list.filter(v => v !== u.machineNo) : [...list, u.machineNo]);
  }
  const submit = async e => {
    e.preventDefault();
    setError('');
    if (!invoiceNo.trim()) return setError('กรุณากรอกเลขที่ Invoice');
    if (!invoiceDate) return setError('กรุณาเลือกวันที่ Invoice');
    if (qtyNum === 0) return setError('กรุณาระบุจำนวนที่จะตัด หรือระบุหมายเลขเครื่อง IT Controller');
    if (branchIds.length > 1) return setError('เครื่องที่เลือกอยู่คนละประเทศกัน ต้องแยกบันทึกทีละประเทศ');
    if (!picked) return setError('กรุณาเลือกใบอนุญาตนำออก/ประเทศที่จะตัดสต็อก');
    if (overRemain) return setError(`ระบุมา ${qtyNum} เครื่อง แต่เหลืออยู่ ${picked.remain} เครื่อง`);
    setSaving(true);
    try {
      await createITControllerDeduction({
        renewalId: picked.id,
        invoiceNo: invoiceNo.trim(),
        invoiceDate,
        units: allUnits,
        qty: qtyNum,
        remark: remark.trim()
      });
      toastSuccess('บันทึกการตัดสต็อกแล้ว');
      onSaved();
    } catch (err) {
      setError(err?.message || 'บันทึกไม่สำเร็จ');
    } finally {
      setSaving(false);
    }
  };
  return <ModalFrame title="บันทึกการตัดสต็อก IT Controller" subtitle="ใช้งาน IT Controller (ตัดสต็อกจาก Invoice)" icon={<CubeIcon className="size-7" />} onClose={onClose}>
      <form className="elp-form sic-form" onSubmit={submit}>
        <FormSection th="ข้อมูลการใช้งาน (Invoice)" en="Invoice Information" icon={<DocumentTextIcon className="size-5" />}>
          <div className="elp-form-split elp-form-split-tight">
            <div className="elp-field">
              <label className="elp-label" htmlFor="sic-inv">
                เลขที่ Invoice <span className="elp-req">*</span>
              </label>
              <input id="sic-inv" type="text" className="elp-input" value={invoiceNo} onChange={e => setInvoiceNo(e.target.value)} maxLength={60} autoFocus />
            </div>
            <div className="elp-field">
              <label className="elp-label">
                วันที่ Invoice <span className="elp-req">*</span>
              </label>
              <DatePickerField value={invoiceDate} onChange={setInvoiceDate} placeholder="เลือกวันที่" />
            </div>
          </div>
        </FormSection>

        <FormSection th="รายละเอียดการตัดสต็อก" en="Stock Deduction Detail" icon={<CubeIcon className="size-5" />}>
          <div className="elp-form-split elp-form-split-tight">
            <div className="elp-field">
              <label className="elp-label">
                ใบอนุญาตนำเข้า <span className="elp-req">*</span>
              </label>
              <SelectField value={importLic} onChange={setImportLic} options={importOptions} searchable placeholder="เลือกใบอนุญาตนำเข้า" searchPlaceholder="พิมพ์เลขที่ใบอนุญาต..." />
            </div>
            <div className="elp-field">
              <label className="elp-label">
                ใบอนุญาตนำออก / ประเทศ {showBranchPicker && <span className="elp-req">*</span>}
              </label>
              {showBranchPicker ? <SelectField value={manualBranchId} onChange={setManualBranchId} options={branchRowsForImport.map(r => ({
                value: String(r.id),
                label: `${countryLabel(r.country) || r.country || DASH} · เหลือ ${r.remain}`
              }))} placeholder="เลือกใบอนุญาตนำออก/ประเทศ" /> : <span className="sic-readonly">
                {picked ? <CountryTag country={picked.country} dash={DASH} /> : <span className="sic-readonly-empty">&nbsp;</span>}
              </span>}
            </div>
          </div>

          <div className="elp-form-split elp-form-split-tight">
            <div className="elp-field">
              <label className="elp-label" htmlFor="sic-qty">
                จำนวนที่ตัด <span className="elp-req">*</span>
              </label>
              <input id="sic-qty" type="number" min="1" className="elp-input" value={allUnits.length > 0 ? allUnits.length : manualQty} disabled={allUnits.length > 0} onChange={e => setManualQty(e.target.value.replace(/[^0-9]/g, ''))} />
              {allUnits.length > 0 && <span className="sic-field-note">
                  นับจากหมายเลขเครื่อง IT Controller ที่ระบุไว้ด้านล่าง — ลบออกให้หมดถ้าต้องการกรอกจำนวนเอง
                </span>}
            </div>
          </div>

          {/* ติ๊กจากทะเบียน หรือพิมพ์หมายเลขเครื่องเองก็ได้ — ไม่บังคับทั้งคู่
              ไม่ระบุหมายเลขเครื่องเลยก็บันทึกได้ โดยใช้แค่ตัวเลขจำนวนที่กรอกไว้ด้านบน
              แต่ถ้าระบุหมายเลขไว้ ระบบจะรู้ว่าเครื่องตัวไหนออกไปแล้วบ้าง ไม่ต้องไปเปิดเอกสารข้างนอกหาเอง */}
          <div className="sic-units">
            <div className="sic-units-head">
              <span className="elp-label">
                เลือกเครื่อง IT Controller จากทะเบียน (ไม่บังคับ)
              </span>
              <span className="sic-units-count">
                ติ๊กแล้ว <b>{chosen.length}</b> จาก {freeUnits.length} เครื่องที่เลือกได้
              </span>
            </div>

            {!importLic ? <p className="sic-units-empty">เลือกใบอนุญาตนำเข้าก่อน</p> : unitsLoading ? <p className="sic-units-empty">กำลังโหลดรายการเครื่อง...</p> : units.length === 0 ? <p className="sic-units-empty">ใบนี้ยังไม่มีเครื่องในทะเบียน — ตรวจว่าอัปโหลดบัญชีแสดงหมายเลขเครื่องแล้วหรือยัง</p> : <>
                <div className="sic-units-tools">
                  <div className="sic-units-search">
                    <MagnifyingGlassIcon className="size-4" />
                    <input type="text" value={unitQ} onChange={e => setUnitQ(e.target.value)} placeholder="ค้นหาหมายเลขเครื่อง" />
                  </div>
                  <button type="button" className="sic-units-all" onClick={() => setChosen(chosen.length === freeUnits.length ? [] : freeUnits.map(u => u.machineNo))}>
                    {chosen.length === freeUnits.length && freeUnits.length > 0 ? 'ล้างที่เลือก' : 'เลือกทั้งหมดที่เลือกได้'}
                  </button>
                </div>

                <ul className="sic-units-list">
                  {shownUnits.map(u => {
                const on = chosen.includes(u.machineNo);
                const lock = u.used || !u.renewalId;
                return <li key={u.machineNo}>
                        <label className={'sic-unit' + (on ? ' is-on' : '') + (lock ? ' is-lock' : '')}>
                          <input type="checkbox" checked={on} disabled={lock} onChange={() => toggleUnit(u)} />
                          <span className="sic-unit-no">{u.machineNo}</span>
                          {u.country && <span className="sic-unit-country">{u.country}</span>}
                          {u.reason && <span className="sic-unit-why">{u.reason}</span>}
                        </label>
                      </li>;
              })}
                  {shownUnits.length === 0 && <li className="sic-units-empty">ไม่พบหมายเลขเครื่องที่ค้นหา</li>}
                </ul>
              </>}

            <div className="sic-units-manual">
              <div className="sic-units-manual-head">
                <label className="elp-label" htmlFor="sic-manual-units">
                  หรือพิมพ์หมายเลขเครื่อง IT Controller เอง (ไม่บังคับ — เว้นว่างได้ถ้าจะกรอกแค่จำนวน)
                </label>
                {/* วางทั้งก้อนจาก Excel ได้ ไม่ต้องไล่พิมพ์ทีละเครื่อง
                    เลขที่วางมาเติมต่อท้ายของเดิม และตัดเลขซ้ำออกให้ */}
                <button type="button" className="sic-units-paste" onClick={() => setPasteOpen(v => !v)}>
                  <ClipboardDocumentListIcon className="size-4" /> วางข้อความ
                </button>
              </div>
              <textarea id="sic-manual-units" className="elp-input elp-textarea" rows={2} value={manualUnitsText} onChange={e => setManualUnitsText(e.target.value)} placeholder={'พิมพ์หรือวางหมายเลขเครื่อง คั่นด้วยจุลภาคหรือขึ้นบรรทัดใหม่'} />
              {manualUnitList.length > 0 && <span className="sic-field-note">
                  พิมพ์/วางไว้ {manualUnitList.length} หมายเลข
                </span>}

              <PasteSerialsBox open={pasteOpen} id="sic-deduct-paste" onCancel={() => setPasteOpen(false)} onApply={pasteManualUnits} />
            </div>

            {branchIds.length > 1 && <p className="sic-units-warn">
                เครื่องที่เลือกอยู่คนละประเทศกัน ยอดถูกตัดจากใบอนุญาตนำออกใบเดียว จึงต้องแยกบันทึกทีละประเทศ
              </p>}
            {overRemain && <p className="sic-units-warn">
                ระบุมา {qtyNum} เครื่อง แต่ใบนี้เหลืออยู่ {picked.remain} เครื่อง
              </p>}
          </div>
        </FormSection>

        <FormSection th="หมายเหตุ" en="Remark" icon={<DocumentTextIcon className="size-5" />}>
          <textarea className="elp-input elp-textarea" value={remark} onChange={e => setRemark(e.target.value)} rows={2} maxLength={500} />
        </FormSection>

        {error && <p className="form-error elp-form-error" role="alert">{error}</p>}

        <div className="elp-modal-actions">
          <button type="button" className="elp-btn-cancel" onClick={onClose} disabled={saving}>
            <XMarkIcon className="size-5" /> ยกเลิก
          </button>
          <button type="submit" className="elp-btn-save" disabled={saving || !valid || !invoiceNo.trim()}>
            <CubeIcon className="size-5" /> {saving ? 'กำลังบันทึก...' : 'บันทึกการตัดสต็อก'}
          </button>
        </div>
      </form>
    </ModalFrame>;
}

// หน้าต่างรายละเอียดของ IT Controller 1 ตัว พร้อมประวัติการตัดของตัวนั้น
function StockDetailModal({
  row,
  history,
  onUndo,
  onEdit,
  onClose
}) {
  // สองแท็บ: ของที่เหลืออยู่ กับ ที่ตัดไปแล้ว
  // เดิมประวัติเป็นตารางแยกบนหน้า ซึ่งรวมทุกเลข IT Controller ไว้ด้วยกัน
  // ต้องไล่หาเองว่าบรรทัดไหนของตัวที่กำลังดู ย้ายมาไว้ในนี้จึงเห็นเฉพาะตัวนี้
  const [tab, setTab] = useState('stock');

  return <ModalFrame title="รายละเอียด IT Controller" subtitle="IT Controller Detail" icon={<CubeIcon className="size-7" />} onClose={onClose}>
      <nav className="elp-tabs" aria-label="ส่วนของ IT Controller">
        <button type="button" className={`elp-tab ${tab === 'stock' ? 'is-active' : ''}`} aria-current={tab === 'stock' ? 'true' : undefined} onClick={() => setTab('stock')}>
          <RectangleStackIcon className="size-5" /> รายการคงเหลือ
        </button>
        <button type="button" className={`elp-tab ${tab === 'history' ? 'is-active' : ''}`} aria-current={tab === 'history' ? 'true' : undefined} onClick={() => setTab('history')}>
          <ClockIcon className="size-5" /> ประวัติการตัดสต็อก
          {history.length > 0 && <span className="elp-tab-count">{history.length}</span>}
        </button>
      </nav>

      <div className="elp-form">
        {tab === 'stock' && <>
          {/* ตัวเลขสามตัวนี้คือสิ่งที่คนเปิดกล่องนี้มาดู ยกขึ้นบนสุดและทำให้อ่านได้ในแวบเดียว */}
          <section className="sic-detail-figures">
            <div className="sic-fig">
              <span className="sic-fig-label">จำนวนเริ่มต้น</span>
              <span className="sic-fig-value">{row.total}<small>เครื่อง</small></span>
            </div>
            <div className="sic-fig sic-fig-used">
              <span className="sic-fig-label">ใช้ไปแล้ว</span>
              <span className="sic-fig-value">{row.used}<small>เครื่อง</small></span>
            </div>
            <div className="sic-fig sic-fig-remain">
              <span className="sic-fig-label">คงเหลือ</span>
              <span className="sic-fig-value">{row.remain}<small>เครื่อง</small></span>
            </div>
          </section>

          <section className="elp-panel">
            <h4 className="elp-section-title">
              <DocumentTextIcon className="size-5" /> ข้อมูลใบอนุญาต
            </h4>
            {/* สองคอลัมน์ ความสูงลดลงครึ่งหนึ่ง กล่องจึงพอดีจอโดยไม่ต้องเลื่อน */}
            <dl className="elp-read sic-detail-grid">
              <DetailRow label="เลข IT Controller"><span className="elp-read-code elp-read-key">{row.itControllerNo || DASH}</span></DetailRow>
              <DetailRow label="วันหมดอายุ">{formatThaiDate(row.expireDate) || DASH}</DetailRow>
              <DetailRow label="เลขใบอนุญาตนำเข้า"><span className="elp-read-code">{row.importLicenseNo || DASH}</span></DetailRow>
              <DetailRow label="เลขใบอนุญาตนำออก"><span className="elp-read-code">{row.exportLicenseNo || DASH}</span></DetailRow>
              <DetailRow label="ประเทศ"><CountryTag country={row.country} dash={DASH} /></DetailRow>
              <DetailRow label="สถานะ"><StockBadge status={row.status} /></DetailRow>
            </dl>
          </section>
        </>}

        {tab === 'history' && <section className="elp-panel">
          {history.length === 0 ? <p className="sic-detail-empty">ยังไม่เคยตัดสต็อกจากใบในสายนี้</p> : <div className="elp-table-wrap">
              <table className="elp-table sic-table">
                <thead>
                  <tr>
                    <th className="elp-col-no">ลำดับ</th>
                    <th>เลขที่ Invoice</th>
                    <th>วันที่ Invoice</th>
                    {/* ตัดจากใบไหน — สายหนึ่งสายมีหลายใบ ของที่ตัดก่อนต่ออายุ
                        ผูกอยู่กับใบเก่า ถ้าไม่บอก คนอ่านจะคิดว่าตัดจากใบที่เปิดดูทั้งหมด */}
                    <th>ตัดจากใบนำออก</th>
                    <th className="elp-col-num">จำนวนที่ใช้</th>
                    <th className="elp-col-num">คงเหลือหลังตัด</th>
                    <th>ผู้บันทึก</th>
                    <th className="sic-col-undo"></th>
                  </tr>
                </thead>
                <tbody>
                  {history.map((h, i) => {
                const list = deductionUnits(h);
                return <Fragment key={h.ID}>
                      <tr className={list.length > 0 ? 'sic-cut-row' : ''}>
                        <td className="elp-col-no">{i + 1}</td>
                        <td><span className="elp-lic elp-lic-export">{h.InvoiceNo || DASH}</span></td>
                        <td className="elp-date">{formatThaiDate(h.InvoiceDate) || DASH}</td>
                        <td>
                          <span className="elp-lic elp-lic-import">{h.ExportLicenseNo || DASH}</span>
                          {h.RenewalID !== row.id && <span className="elp-cut-on">ใบก่อนต่ออายุ</span>}
                        </td>
                        <td className="elp-col-num sic-minus">-{h.Qty}</td>
                        <td className="elp-col-num">{h.BalanceAfter}</td>
                        <td className="sic-by">
                          <span className="sic-by-name">{h.UserName || DASH}</span>
                          <span className="sic-by-when">{stamp(h.CreatedAt)}</span>
                        </td>
                        <td className="sic-col-undo">
                          <div className="sic-cut-acts">
                            {/* แก้ไขได้ เผื่อ user พิมพ์เลขที่/วันที่ Invoice หรือหมายเลขเครื่องผิด
                                ของเดิมต้องกดยกเลิกรายการแล้วบันทึกใหม่ทั้งใบ */}
                            {onEdit && <button type="button" className="sic-undo sic-edit" title="แก้ไขรายการนี้" aria-label="แก้ไขรายการนี้" onClick={() => onEdit(h)}>
                                <PencilSquareIcon className="size-4" />
                              </button>}
                            <button type="button" className="sic-undo" title="ยกเลิกรายการนี้และคืนยอด" aria-label="ยกเลิกรายการนี้และคืนยอด" onClick={() => onUndo(h)}>
                              <TrashIcon className="size-4" />
                            </button>
                          </div>
                        </td>
                      </tr>

                      {/* หมายเลขเครื่องอยู่บรรทัดใต้แถว ไม่ใช่คอลัมน์ของตัวเอง
                          ตัดครั้งเดียวได้หลายสิบเครื่อง ใส่เป็นคอลัมน์จะดันตารางจนล้นกรอบ */}
                      {list.length > 0 && <tr className="sic-cut-sub">
                          <td colSpan={8}>
                            <span className="sic-cut-sub-label">หมายเลขเครื่อง</span>
                            {list.map(no => <span className="sic-cut-unit" key={no}>{no}</span>)}
                          </td>
                        </tr>}
                    </Fragment>;
              })}
                </tbody>
              </table>
            </div>}
        </section>}

        <div className="elp-modal-actions">
          <button type="button" className="elp-btn-cancel" onClick={onClose}>
            <XMarkIcon className="size-5" /> ปิด
          </button>
        </div>
      </div>
    </ModalFrame>;
}

function DetailRow({
  label,
  children
}) {
  return <div className="elp-read-row">
      <dt>{label}</dt>
      <dd>{children}</dd>
    </div>;
}

// ---- โครงหน้าต่าง ----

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

function ModalFrame({
  title,
  subtitle,
  icon,
  onClose,
  children
}) {
  useEffect(() => {
    const onKey = e => {
      if (e.key === 'Escape') onClose();
    };
    document.addEventListener('keydown', onKey);
    return () => document.removeEventListener('keydown', onKey);
  }, [onClose]);
  return <div className="elp-overlay" role="dialog" aria-modal="true" aria-label={title}>
      <button type="button" className="elp-overlay-backdrop" aria-label="ปิด" onClick={onClose} />
      <div className="elp-modal elp-modal-wide">
        <header className="elp-modal-head">
          <span className="elp-modal-head-icon">{icon}</span>
          <span className="elp-modal-head-text">
            <span className="elp-modal-head-th">{title}</span>
            <span className="elp-modal-head-en">{subtitle}</span>
          </span>
          <button type="button" className="elp-modal-close" onClick={onClose} aria-label="ปิด">
            <XMarkIcon className="size-6" />
          </button>
        </header>
        <div className="elp-modal-body">{children}</div>
      </div>
    </div>;
}
