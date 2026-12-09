import { Fragment, useCallback, useEffect, useMemo, useRef, useState } from 'react';
import SelectField from './Selectfield.jsx';
import DatePickerField from '../components/DatePickerField.jsx';
import { getLicenseRenewals, getImportLicenseOptions, createLicenseExport, renewLicenseExport, updateLicenseRenewal, deleteLicenseRenewal, exportLicenseRemaining } from '../api/licenseRenewal.js';
import { listManualCloses, closeLicenseManually, reopenLicenseManually } from '../api/licenseOverview.js';
import { createITControllerDeduction, getITControllerDeductions, deleteITControllerDeduction, exportITControllerStock } from '../api/itController.js';
import { licenseDaysLabel } from '../api/licenseOverview.js';
import CountryTag from './CountryFlag.jsx';
import EditDeductionModal from './EditDeductionModal.jsx';
import PasteSerialsBox from './PasteSerialsBox.jsx';
import { addMonthsClamped, EXPORT_LICENSE_VALIDITY_MONTHS } from '../lib/exportLicenseRules.js';
import { countryLabel } from '../api/licenseOverview.js';
import { formatThaiDate } from '../lib/licenseExpiry.js';
import { confirmDelete, toastError, toastSuccess } from '../lib/toast.js';
import { ArrowDownTrayIcon, ArrowPathIcon, CalendarDaysIcon, CheckCircleIcon, ChevronDownIcon, ClipboardDocumentListIcon, ClockIcon, CubeIcon, DocumentTextIcon, ExclamationTriangleIcon, EyeIcon, LockClosedIcon, FunnelIcon, GlobeAltIcon, InformationCircleIcon, MagnifyingGlassIcon, MinusIcon, PencilSquareIcon, PlusIcon, RectangleStackIcon, TrashIcon, XCircleIcon, XMarkIcon } from './icons.jsx';

// ---------------------------------------------------------------------------
// แท็บ "ใบอนุญาตนำออก"
//
// 1 แถว = 1 สายประเทศของใบนำเข้าใบหนึ่ง และแสดง "ใบนำออกฉบับล่าสุด" ของสายนั้น
//
// ไม่ได้ไล่ทุกแถวในชีตต่ออายุ เพราะใบที่ต่อไปแล้วคือประวัติ ไม่ใช่ใบที่ใช้อยู่
// ถ้าเอามากางรวมกัน คนจะเห็นเลขใบเก่ากับใหม่ปนกันแล้วหยิบผิดใบ
// ของเก่าทั้งโซ่ดูได้ที่แท็บประวัติการต่ออายุ
//
// ใบนำเข้า 1 ใบที่แบ่งโควต้าหลายประเทศจึงมีหลายแถว เช่น IMP-001 มีทั้ง
// Indonesia และ Malaysia แยกบรรทัดกัน เพราะแต่ละประเทศต่ออายุของตัวเองคนละรอบ
// ---------------------------------------------------------------------------

const DASH = '—';
const ALL = '__all__';

const STATUS_OPTIONS = [{
  value: ALL,
  label: 'ทั้งหมด'
}, {
  value: 'VALID',
  label: 'ปกติ'
}, {
  value: 'EXPIRING',
  label: 'ใกล้หมดอายุ'
}, {
  value: 'EXPIRED',
  label: 'หมดอายุแล้ว'
}, {
  value: 'USED_UP',
  label: 'นำออกแล้ว'
}];

// ป้ายสถานะ — ไอคอนต่างกันด้วย ไม่ใช่แค่สี เพราะคนตาบอดสีแยกสีแดงกับเขียวไม่ออก
const STATUS_LOOK = {
  VALID: {
    cls: 'elp-badge-ok',
    icon: CheckCircleIcon,
    text: 'ปกติ'
  },
  EXPIRING: {
    cls: 'elp-badge-warn',
    icon: ExclamationTriangleIcon,
    text: 'ใกล้หมดอายุ'
  },
  EXPIRED: {
    cls: 'elp-badge-bad',
    icon: XCircleIcon,
    text: 'หมดอายุแล้ว'
  },
  // คงเหลือ = 0 แปลว่าของบนใบถูกนำออกไปครบแล้ว ซึ่งคืองานจบ ไม่ใช่ปัญหา
  // ของเดิมขึ้นว่า "โควต้าหมด" สีส้ม อ่านแล้วเหมือนมีอะไรต้องรีบจัดการ
  USED_UP: {
    cls: 'elp-badge-done',
    icon: CubeIcon,
    text: 'นำออกแล้ว'
  },

  // ปิดด้วยการกดอนุมัติของคน ไม่ใช่เพราะยอดลงถึง 0 เอง
  CLOSED: {
    cls: 'elp-badge-done',
    icon: CheckCircleIcon,
    text: 'นำออกแล้ว'
  },
  OVER_USED: {
    cls: 'elp-badge-bad',
    icon: ExclamationTriangleIcon,
    text: 'ใช้เกินโควต้า'
  },
  NO_LICENSE: {
    cls: 'elp-badge-muted',
    icon: DocumentTextIcon,
    text: 'ยังไม่ออกใบ'
  },
  NO_DATE: {
    cls: 'elp-badge-muted',
    icon: CalendarDaysIcon,
    text: 'ไม่มีวันหมดอายุ'
  }
};

// StatusBadge: ป้ายสถานะบรรทัดเดียว และจำนวนวันอยู่ใต้ป้าย ไม่ยัดเข้าไปข้างใน
//
// ของเดิมยัดสองบรรทัดไว้ในป้ายทรงแคปซูล ตัวหนังสือเลยเบียดขอบโค้งจนดูอึดอัด
// แยกจำนวนวันออกมาข้างนอก ป้ายจึงเหลือข้อความเดียวและสูงเท่ากันทุกแถว
export function StatusBadge({
  status,
  daysLeft,
  inline = false
}) {
  const look = STATUS_LOOK[status] || STATUS_LOOK.NO_DATE;
  const days = typeof daysLeft === 'number' ? Math.abs(daysLeft) : null;
  const detail = days != null ? status === 'EXPIRED' ? `เกินกำหนด ${days} วัน` : `เหลือ ${days} วัน` : licenseDaysLabel(status, daysLeft);
  return <span className={`elp-status ${inline ? 'elp-status-inline' : ''}`}>
      <span className={`elp-badge ${look.cls}`}>
        <span className="elp-badge-dot" />
        {look.text}
      </span>
      {detail && <span className="elp-status-detail">{detail}</span>}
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

// rowTime: ใบไหนใหม่กว่ากันในสายเดียวกัน
// เรียงตามวันที่ออกใบก่อน ถ้าไม่มีวันก็ใช้ลำดับในไฟล์ แล้วค่อย id
// lastTouched: แถวนี้ถูกบันทึกหรือแก้ครั้งล่าสุดเมื่อไหร่
//
// UpdatedAt มาจากฐานข้อมูล ขยับทุกครั้งที่สร้างหรือแก้ (รวมถึงตอนตัด/คืนสต็อก
// ซึ่งไปแก้ยอดคงเหลือของแถวนี้) ส่วน UploadDate ขยับตอนอัปไฟล์ทับ
//
// เอาค่าที่ใหม่ที่สุดจากทั้งสองช่อง ไม่ใช่ช่องแรกที่มีค่า — ทั้งคู่คือ
// "ครั้งล่าสุดที่มีอะไรเกิดขึ้นกับแถวนี้" คนละทางกัน และไม่ได้ขยับพร้อมกันเสมอ
// แถวเก่าที่บันทึกไว้ก่อนมีคอลัมน์ UpdatedAt จะมีแต่ UploadDate
//
// ปัดลงเป็นนาที เพราะแถวที่มาจากไฟล์อัปเดียวกันต่างกันแค่เสี้ยววินาที
// ตามลำดับที่เขียนลงฐานข้อมูล ถ้าเทียบละเอียดกว่านี้ ลำดับสำรอง (เลขใบ/ประเทศ)
// จะไม่มีโอกาสได้ทำงาน ทั้งตารางจะเรียงตามลำดับแถวในไฟล์แทน
function lastTouched(r) {
  let max = 0;
  for (const v of [r.UpdatedAt, r.UploadDate]) {
    const t = v ? new Date(v).getTime() : NaN;
    if (!Number.isNaN(t) && t > max) max = t;
  }
  return Math.floor(max / 60000);
}

// branchTouched: ทั้งสายถูกแตะล่าสุดเมื่อไหร่
// ต่ออายุคือการเพิ่มแถวใหม่เข้าสาย สายนั้นจึงต้องนับว่าเพิ่งถูกแตะด้วย
function branchTouched(b) {
  return (b.chain || [b.row]).reduce((max, r) => Math.max(max, lastTouched(r)), 0);
}

function rowTime(r) {
  const t = r.IssueDate ? new Date(r.IssueDate).getTime() : NaN;
  return Number.isNaN(t) ? null : t;
}
function isNewer(a, b) {
  const ta = rowTime(a);
  const tb = rowTime(b);
  if (ta != null && tb != null && ta !== tb) return ta > tb;
  if (ta != null && tb == null) return true;
  if (ta == null && tb != null) return false;
  const sa = Number(a.SortOrder || 0);
  const sb = Number(b.SortOrder || 0);
  if (sa !== sb) return sa > sb;
  return Number(a.ID || 0) > Number(b.ID || 0);
}

// currentBranches: ย่อแถวทั้งหมดให้เหลือใบปัจจุบันของแต่ละสาย (ใบนำเข้า + ประเทศ)
//
// เก็บทุกแถวของสายไว้ด้วย (chain) เพราะแท็บประวัติการต่ออายุในหน้าต่างรายละเอียด
// ต้องกางให้เห็นทั้งโซ่ ตั้งแต่ใบแรกจนถึงใบที่ใช้อยู่
function currentBranches(rows) {
  const byBranch = new Map();
  for (const r of rows) {
    const imp = String(r.ImportLicenseNo || '').trim();
    const exp = String(r.ExportLicenseNo || '').trim();
    // ใบนำออกที่ใบนำเข้าถูกลบไปแล้ว ต้องยังขึ้นในหน้านี้ ไม่งั้นลบใบนำเข้า
    // แล้วใบนำออกจะหายไปจากหน้าจอทั้งที่ข้อมูลยังอยู่ครบในฐานข้อมูล
    // แยกเป็นสายรายใบ ไม่ยุบรวมกัน ใบคนละใบที่ส่งประเทศเดียวกันจะได้ไม่ปนสายกัน
    if (!imp && !exp) continue;
    const key = imp ? `${imp.toUpperCase()}|${String(r.Country || '').trim().toUpperCase()}` : `\u0000orphan|${exp.toUpperCase()}`;
    const cur = byBranch.get(key);
    if (!cur) {
      byBranch.set(key, {
        latest: r,
        chain: [r]
      });
      continue;
    }
    cur.chain.push(r);
    if (isNewer(r, cur.latest)) cur.latest = r;
  }
  return [...byBranch.values()].map(({
    latest,
    chain
  }) => ({
    row: latest,
    renewalCount: chain.length - 1,
    // เรียงจากใบเก่าสุดไปใบล่าสุด ประวัติจึงอ่านไล่ลงตามเวลาจริง
    chain: [...chain].sort((a, b) => isNewer(a, b) ? 1 : -1)
  }));
}

export default function ExportLicensePanel() {
  const [rows, setRows] = useState([]);
  const [loading, setLoading] = useState(false);
  const [loadError, setLoadError] = useState('');

  const [keyword, setKeyword] = useState('');
  const [country, setCountry] = useState(ALL);
  const [status, setStatus] = useState(ALL);

  const [addOpen, setAddOpen] = useState(false);
  const [renewTarget, setRenewTarget] = useState(null);
  const [deductTarget, setDeductTarget] = useState(null);

  // ใบที่คนกดอนุมัติปิดเอง — เก็บเป็นคีย์ของเลขใบนำออก
  const [closeTarget, setCloseTarget] = useState(null);
  const [closedMap, setClosedMap] = useState({});
  const [detailTarget, setDetailTarget] = useState(null);

  // ปุ่ม Export Excel มีสองรูปแบบให้เลือก: ใบอนุญาต (License) กับ IT Controller
  // exportKind = รูปแบบที่กำลังสร้างไฟล์อยู่ตอนนี้ (ใช้ปิดปุ่ม + ขึ้นข้อความโหลด)
  const [exportOpen, setExportOpen] = useState(false);
  const [exportKind, setExportKind] = useState(null);
  const exportRef = useRef(null);

  const [options, setOptions] = useState([]);
  // ประเทศที่ขึ้นให้เลือกเป็นตัวเลือกสำเร็จในฟอร์มเพิ่มใบนำออก — มาจาก backend
  // เพิ่มประเทศที่ใช้บ่อยจะได้แก้ที่เดียว ไม่ใช่เขียนรายชื่อซ้ำไว้ทั้งสองฝั่ง
  const [countryChoices, setCountryChoices] = useState([]);
  const load = useCallback(async () => {
    setLoading(true);
    setLoadError('');
    try {
      const data = await getLicenseRenewals();
      setRows(Array.isArray(data?.rows) ? data.rows : []);
    } catch (err) {
      setLoadError(err?.message || 'โหลดข้อมูลไม่สำเร็จ');
    } finally {
      setLoading(false);
    }
  }, []);
  const loadCloses = useCallback(async () => {
    try {
      const data = await listManualCloses();
      const map = {};
      for (const row of data?.rows || []) {
        if (String(row.licenseType || '').toUpperCase() !== 'EXPORT') continue;
        map[codeKey(row.licenseNo)] = row;
      }
      setClosedMap(map);
    } catch {
      // อ่านไม่ได้ก็แค่ไม่มีใบไหนขึ้นว่าปิด ไม่ควรทำให้ทั้งแท็บพัง
      setClosedMap({});
    }
  }, []);

  const loadOptions = useCallback(async () => {
    try {
      const data = await getImportLicenseOptions();
      setOptions(Array.isArray(data?.items) ? data.items : []);
      setCountryChoices(Array.isArray(data?.countryOptions) ? data.countryOptions : []);
    } catch {
      // ตัวเลือกโหลดไม่ได้ไม่ควรทำให้ทั้งหน้าพัง — ฟอร์มจะบอกเองตอนเปิด
      setOptions([]);
      setCountryChoices([]);
    }
  }, []);
  useEffect(() => {
    load();
    loadOptions();
    loadCloses();
  }, [load, loadOptions, loadCloses]);

  const branches = useMemo(() => currentBranches(rows), [rows]);

  // สถานะที่เอาไปแสดงจริง — ใบที่คนกดปิดเองจะขึ้นว่า "นำออกแล้ว"
  // ไม่ว่าวันหมดอายุหรือยอดคงเหลือจะบอกว่าอะไร เพราะคนหน้างานตัดสินแล้วว่าจบ
  const statusOf = useCallback(r => closedMap[codeKey(r.ExportLicenseNo)] ? 'CLOSED' : r.Status, [closedMap]);
  const countryOptions = useMemo(() => {
    const seen = new Map();
    for (const b of branches) {
      const raw = String(b.row.Country || '').trim();
      if (!raw) continue;
      const key = raw.toUpperCase();
      if (!seen.has(key)) seen.set(key, countryLabel(key) || raw);
    }
    return [{
      value: ALL,
      label: 'ทุกประเทศ'
    }, ...[...seen.entries()].sort((a, b) => a[1].localeCompare(b[1])).map(([value, label]) => ({
      value,
      label
    }))];
  }, [branches]);
  // ยอดสรุปคิดจากทุกสาย ไม่ใช่จากที่กรองอยู่
  // คนอ่านยอดรวมต้องการยอดทั้งหมด ไม่ใช่ยอดของสิ่งที่เห็นบนจอตอนนี้
  // 1 สาย = ใบนำเข้า 1 ใบ ต่อ 1 ประเทศ ตรงกับ 1 บรรทัดในตาราง
  // ยอดเครื่องนับจากแถวที่อยู่ในตารางจริง (ใบล่าสุดของแต่ละสาย)
  // ไม่ได้ไปดึงยอดรวมทั้งระบบมา เพราะตัวเลขบนการ์ดกับตารางต้องตรงกันเสมอ
  //
  // นับเฉพาะใบที่กรอกช่องคงเหลือไว้ ใบที่ไม่ได้กรอกแปลว่าไฟล์ไม่ได้บอกยอด
  // เอามารวมไม่ได้ ไม่งั้นยอด "ใช้ไปแล้ว" จะบวมขึ้นมาเอง
  const stats = useMemo(() => {
    const out = { total: branches.length, nearExpiry: 0, expired: 0, units: 0, used: 0, remain: 0 };
    for (const b of branches) {
      const r = b.row;
      const st = statusOf(r);
      if (st === 'EXPIRING') out.nearExpiry++;else if (st === 'EXPIRED') out.expired++;
      if (!r.HasRemain) continue;
      out.units += r.Stock || 0;
      out.remain += r.Remain || 0;
      out.used += Math.max(0, (r.Stock || 0) - (r.Remain || 0));
    }
    return out;
  }, [branches, statusOf]);

  const visible = useMemo(() => {
    const kw = keyword.trim().toUpperCase();
    return branches.filter(b => {
      const r = b.row;
      if (country !== ALL && String(r.Country || '').trim().toUpperCase() !== country) return false;
      // เลือก "นำออกแล้ว" ต้องได้ทั้งใบที่ยอดลงถึง 0 เองและใบที่คนกดปิด
      // สองอย่างนี้ขึ้นป้ายเดียวกันบนตาราง ถ้ากรองได้แค่อย่างเดียวจะงง
      if (status !== ALL) {
        const st = statusOf(r);
        const hit = st === status || (status === 'USED_UP' && st === 'CLOSED');
        if (!hit) return false;
      }
      if (!kw) return true;
      return [r.ImportLicenseNo, r.ExportLicenseNo, r.Country, r.ITControllerModel].some(v => String(v || '').toUpperCase().includes(kw));
      // เพิ่งบันทึกหรือเพิ่งแก้ ขึ้นหน้าแรกเสมอ ใหม่ไปเก่า
      // คนที่เพิ่งกดบันทึกหรือเพิ่งตัดสต็อกจะได้เห็นผลทันที โดยไม่ต้องไล่หาหรือเปลี่ยนหน้า
      // เวลาเท่ากัน (เช่นมาจากไฟล์อัปเดียวกัน) ค่อยเรียงตามเลขใบให้คงที่
    }).sort((a, b) => branchTouched(b) - branchTouched(a) || String(a.row.ImportLicenseNo || '').localeCompare(String(b.row.ImportLicenseNo || '')) || String(a.row.Country || '').localeCompare(String(b.row.Country || '')));
  }, [branches, keyword, country, status]);
  // ปิดเมนูเลือกรูปแบบ Export เมื่อคลิกนอกกล่อง เหมือนที่ SelectField ทำ
  useEffect(() => {
    if (!exportOpen) return;
    function onOutside(e) {
      if (exportRef.current && !exportRef.current.contains(e.target)) setExportOpen(false);
    }
    document.addEventListener('mousedown', onOutside);
    return () => document.removeEventListener('mousedown', onOutside);
  }, [exportOpen]);

  // ไฟล์รายงานสร้างฝั่ง backend ไม่ได้เอาข้อมูลบนจอไปทำ
  // เพราะตารางบนจอถูกกรองอยู่ แต่รายงานต้องครบทุกใบเสมอ
  const handleExportLicense = useCallback(async () => {
    setExportOpen(false);
    setExportKind('license');
    try {
      await exportLicenseRemaining();
    } catch (err) {
      toastError(err?.message || 'ดาวน์โหลดไม่สำเร็จ');
    } finally {
      setExportKind(null);
    }
  }, []);

  // Export Excel IT Controller — ไฟล์เดียวกับที่หน้าจัดการสต็อก IT Controller สร้าง
  // (ยอดคงเหลือ / Invoice ที่ตัดไปแล้ว) ย้ายมาเป็นตัวเลือกที่ปุ่มเดียวกันนี้แทน
  const handleExportITController = useCallback(async () => {
    setExportOpen(false);
    setExportKind('itController');
    try {
      await exportITControllerStock();
    } catch (err) {
      toastError(err?.message || 'ดาวน์โหลดไม่สำเร็จ');
    } finally {
      setExportKind(null);
    }
  }, []);

  // ยกเลิกการปิดใบ — คืนสถานะกลับไปตามวันหมดอายุและยอดคงเหลือเหมือนเดิม
  const reopen = async r => {
    const no = String(r.ExportLicenseNo || '').trim();
    if (!no) return;
    const ok = await confirmDelete({
      title: `ยกเลิกการปิดใบ ${no}`,
      message: 'สถานะจะกลับไปคิดจากวันหมดอายุและยอดคงเหลือตามเดิม',
      confirmText: 'ยกเลิกการปิด'
    });
    if (!ok) return;
    try {
      await reopenLicenseManually({ type: 'EXPORT', licenseNo: no });
      toastSuccess('ยกเลิกการปิดใบแล้ว');
      loadCloses();
    } catch (err) {
      toastError(err?.message || 'ยกเลิกไม่สำเร็จ');
    }
  };

  const afterChange = useCallback(() => {
    setAddOpen(false);
    setRenewTarget(null);
    setDetailTarget(null);
    setDeductTarget(null);
    load();
    loadOptions();
  }, [load, loadOptions]);
  return <div className="elp">
      <div className="elp-head">
        <div className="elp-head-title">
          <span className="elp-head-icon">
            <RectangleStackIcon className="size-5" />
          </span>
          <span className="elp-head-text">
            <span className="elp-head-th">รายการใบอนุญาตนำออก</span>
            <span className="elp-head-en">Export License List</span>
          </span>
        </div>
        <div className="elp-head-actions">
          <button type="button" className="elp-btn-primary" onClick={() => setAddOpen(true)}>
            <PlusIcon className="size-5" /> เพิ่มใบอนุญาตนำออก
          </button>
          <div className="elp-export" ref={exportRef}>
            <button type="button" className="elp-btn-ghost elp-export-trigger" onClick={() => setExportOpen(o => !o)} disabled={!!exportKind} aria-haspopup="menu" aria-expanded={exportOpen}>
              <ArrowDownTrayIcon className="size-5" />
              {exportKind ? 'กำลังสร้าง Excel...' : 'Export Excel'}
              <ChevronDownIcon className={`size-4 elp-export-chevron${exportOpen ? ' is-open' : ''}`} />
            </button>

            {exportOpen && <ul className="elp-export-menu" role="menu">
                <li role="none">
                  <button type="button" role="menuitem" className="elp-export-option" onClick={handleExportLicense}>
                    <DocumentTextIcon className="size-4" />
                    <span className="elp-export-option-text">
                      <span className="elp-export-option-th">ใบอนุญาต (License)</span>
                      <span className="elp-export-option-en">รายการใบอนุญาตนำออกคงเหลือ</span>
                    </span>
                  </button>
                </li>
                <li role="none">
                  <button type="button" role="menuitem" className="elp-export-option" onClick={handleExportITController}>
                    <CubeIcon className="size-4" />
                    <span className="elp-export-option-text">
                      <span className="elp-export-option-th">IT Controller</span>
                      <span className="elp-export-option-en">สต็อกและประวัติการตัด IT Controller</span>
                    </span>
                  </button>
                </li>
              </ul>}
          </div>
        </div>
      </div>

      {/* การ์ดสรุปแถวเดียว สามใบแรกนับ "ใบ" สามใบหลังนับ "เครื่อง"
          รวมมาจากหน้า Stock IT Controller เดิม เพราะเป็นยอดของใบนำออกชุดเดียวกัน
          แยกสองหน้าแล้วต้องสลับไปมาเพื่อดูว่าใบนี้เหลือกี่เครื่อง */}
      <div className="sic-stats elp-stats elp-stats-6">
        {[{
        th: 'ใบอนุญาตนำออก',
        en: 'Export Licenses',
        value: stats.total,
        unit: 'ใบ',
        tone: 'plain',
        icon: <DocumentTextIcon className="size-5" />
      }, {
        th: 'ใกล้หมดอายุ',
        en: 'Near Expiry',
        value: stats.nearExpiry,
        unit: 'ใบ',
        tone: 'warn',
        icon: <ClockIcon className="size-5" />
      }, {
        th: 'หมดอายุแล้ว',
        en: 'Expired',
        value: stats.expired,
        unit: 'ใบ',
        tone: 'danger',
        icon: <XCircleIcon className="size-5" />
      }, {
        th: 'จำนวนเครื่องทั้งหมด',
        en: 'Total Units',
        value: stats.units,
        unit: 'เครื่อง',
        tone: 'plain',
        icon: <CubeIcon className="size-5" />
      }, {
        th: 'ใช้ไปแล้ว',
        en: 'Used',
        value: stats.used,
        unit: 'เครื่อง',
        tone: 'used',
        icon: <ArrowDownTrayIcon className="size-5" />
      }, {
        th: 'คงเหลือ',
        en: 'Remaining',
        value: stats.remain,
        unit: 'เครื่อง',
        tone: 'remain',
        icon: <RectangleStackIcon className="size-5" />
      }].map(s => <div className={`sic-stat sic-stat-${s.tone}`} key={s.th}>
            <span className="sic-stat-icon">{s.icon}</span>
            <span className="sic-stat-text">
              <span className="sic-stat-th">{s.th}</span>
              <span className="sic-stat-en">{s.en}</span>
            </span>
            <span className="sic-stat-value">
              {s.value ?? 0}
              <span className="sic-stat-unit">{s.unit}</span>
            </span>
          </div>)}
      </div>

      {/* ใช้คลาสชุดเดียวกับแถวกรองของแท็บใบอนุญาตนำเข้า ไม่ได้ก๊อปสไตล์มาเขียนซ้ำ
          สองแท็บนี้อยู่หน้าเดียวกัน ถ้าสีหรือขนาดต่างกันนิดเดียวจะเห็นทันทีตอนสลับแท็บ */}
      <div className="lo-toolbar">
        <div className="lo-search">
          <MagnifyingGlassIcon className="size-5 lo-search-icon" />
          <input type="text" className="lo-search-input" value={keyword} onChange={e => setKeyword(e.target.value)} placeholder="ค้นหาเลขที่ใบอนุญาตนำเข้า / นำออก ..." aria-label="ค้นหาใบอนุญาต" />
        </div>

        <div className="lo-filter-chip">
          <GlobeAltIcon className="size-5 lo-filter-chip-icon" />
          <span className="lo-filter-chip-label">ประเทศ :</span>
          <SelectField value={country} onChange={setCountry} options={countryOptions} />
        </div>

        <div className="lo-filter-chip">
          <FunnelIcon className="size-5 lo-filter-chip-icon" />
          <span className="lo-filter-chip-label">สถานะ :</span>
          <SelectField value={status} onChange={setStatus} options={STATUS_OPTIONS} />
        </div>

        <div className="lo-head-actions">
          <button type="button" className="wh-modal-cancel" onClick={load} disabled={loading}>
            <ArrowPathIcon className="size-4" /> รีเฟรช
          </button>
        </div>
      </div>

      {loadError && <p className="form-error" role="alert">{loadError}</p>}

      <div className="elp-table-wrap">
        <table className="elp-table">
          <thead>
            <tr>
              <th className="elp-col-no">ลำดับ</th>
              <th>เลขที่ใบอนุญาตนำเข้า<span className="elp-th-en">(Import License)</span></th>
              <th>ประเทศ</th>
              <th>เลขที่ใบอนุญาตนำออก<span className="elp-th-en">(Export License)</span></th>
              <th className="elp-col-num">ใช้ไป<span className="elp-th-en">(เครื่อง)</span></th>
              <th className="elp-col-num">คงเหลือ<span className="elp-th-en">(เครื่อง)</span></th>
              <th>วันหมดอายุ</th>
              <th>สถานะ</th>
              <th className="elp-col-act">ดำเนินการ</th>
            </tr>
          </thead>
          <tbody>
            {visible.length === 0 && <tr>
                <td colSpan={9} className="elp-empty">
                  {loading ? 'กำลังโหลด...' : 'ยังไม่มีใบอนุญาตนำออกที่ตรงกับเงื่อนไข'}
                </td>
              </tr>}
            {visible.map((b, i) => {
            const r = b.row;
            const used = Math.max(0, (r.Stock || 0) - (r.Remain || 0));
            return <tr key={r.ID}>
                  <td className="elp-col-no">{i + 1}</td>
                  <td>
                    <span className="elp-lic elp-lic-import">{r.ImportLicenseNo || DASH}</span>
                  </td>
                  <td className="elp-country"><CountryTag country={r.Country} dash={DASH} /></td>
                  <td>
                    <span className="elp-lic elp-lic-export">{r.ExportLicenseNo || DASH}</span>
                    {b.renewalCount > 0 && <span className="elp-renew-count">ต่อมาแล้ว {b.renewalCount} ครั้ง</span>}
                  </td>
                  <td className="elp-col-num">{used}</td>
                  <td className="elp-col-num">
                    <span className={`elp-remain ${(r.Remain || 0) <= 0 ? 'elp-remain-out' : ''}`}>
                      {r.HasRemain ? r.Remain : DASH}
                    </span>
                  </td>
                  <td className="elp-date">{formatThaiDate(r.ExpireDate) || DASH}</td>
                  <td>
                    <StatusBadge status={statusOf(r)} daysLeft={r.DaysLeft} />
                    {closedMap[codeKey(r.ExportLicenseNo)] && <span className="elp-closed-by" title={closedMap[codeKey(r.ExportLicenseNo)].note || 'ปิดโดยการอนุมัติ'}>
                        ปิดโดย {closedMap[codeKey(r.ExportLicenseNo)].closedBy || 'ผู้ใช้'}
                      </span>}
                  </td>
                  <td className="elp-col-act">
                    <div className="elp-actions">
                      <button type="button" className="elp-btn-row" onClick={() => setDetailTarget(b)}>
                        <EyeIcon className="size-4" /> รายละเอียด
                      </button>
                      <button type="button" className="elp-btn-row elp-btn-row-key" onClick={() => setRenewTarget(b)}>
                        <ArrowPathIcon className="size-4" /> ต่ออายุ
                      </button>
                      {/* ตัดสต็อกได้เฉพาะใบที่ระบุยอดคงเหลือไว้และยังมีของ
                          ใบที่ไม่ได้กรอกยอด backend ก็ปฏิเสธอยู่แล้ว ปิดปุ่มไว้ตั้งแต่ต้นดีกว่า */}
                      <button type="button" className="elp-btn-row elp-btn-row-cut" onClick={() => setDeductTarget(b)} disabled={!r.HasRemain || (r.Remain || 0) <= 0} title={!r.HasRemain ? 'ใบนี้ไม่ได้ระบุยอดคงเหลือไว้' : (r.Remain || 0) <= 0 ? 'ใบนี้ตัดครบแล้ว' : 'บันทึก Invoice เพื่อตัดสต็อก'}>
                        <CubeIcon className="size-4" /> ตัดสต็อก
                      </button>

                      {/* ปิดไปแล้วต้องถอยกลับได้ ไม่งั้นกดพลาดครั้งเดียวแก้ไม่ได้ */}
                      {closedMap[codeKey(r.ExportLicenseNo)] ? <button type="button" className="elp-btn-row" onClick={() => reopen(r)} title={`ยกเลิกการปิดใบ ${r.ExportLicenseNo || ''}`.trim()}>
                          <ArrowPathIcon className="size-4" /> ยกเลิกปิดใบ
                        </button> : <button type="button" className="elp-btn-row elp-btn-row-done" onClick={() => setCloseTarget(b)} title="ปิดใบนี้ว่านำออกแล้ว">
                          <CheckCircleIcon className="size-4" /> อนุมัติปิดใบ
                        </button>}
                    </div>
                  </td>
                </tr>;
          })}
          </tbody>
        </table>
      </div>

      {addOpen && <AddExportLicenseModal options={options} countryChoices={countryChoices} onClose={() => setAddOpen(false)} onSaved={afterChange} />}

      {renewTarget && <RenewExportLicenseModal branch={renewTarget} onClose={() => setRenewTarget(null)} onSaved={afterChange} />}

      {deductTarget && <DeductStockModal branch={deductTarget} onClose={() => setDeductTarget(null)} onSaved={afterChange} />}

      {closeTarget && <CloseExportLicenseModal branch={closeTarget} onClose={() => setCloseTarget(null)} onSaved={() => {
      setCloseTarget(null);
      loadCloses();
    }} />}

      {detailTarget && <ExportLicenseDetailModal branch={detailTarget} closed={!!closedMap[codeKey(detailTarget.row?.ExportLicenseNo)]} closeInfo={closedMap[codeKey(detailTarget.row?.ExportLicenseNo)] || null} onClose={() => setDetailTarget(null)} onSaved={afterChange} onDeleted={afterChange} />}

    </div>;
}

// ---------------------------------------------------------------------------
// ฟอร์มเพิ่มใบอนุญาตนำออก
//
// ทุกช่องกรอกอิสระจากกัน ไม่มีช่องไหนล็อกรอช่องอื่นอีกแล้ว:
// - เลขที่ใบอนุญาตนำเข้า เลือกจากใบที่มีอยู่แล้ว หรือพิมพ์เลขใหม่เองก็ได้
//   (ใบนำเข้านั้นจะเคยอยู่ในระบบมาก่อนหรือไม่ก็ไม่เกี่ยว)
// - ประเทศเลือกได้เองจากรายชื่อที่ระบบรองรับ ไม่ได้ถูกกรองตามใบนำเข้าที่เลือกแล้ว
// - จำนวนกรอกเองตามจริง ไม่มีการเทียบกับโควต้าใบนำเข้าอีกต่อไป
// ---------------------------------------------------------------------------

// ประเทศที่ขึ้นให้เลือกเป็นตัวเลือกสำเร็จ ถ้า backend ส่งรายชื่อมาไม่ได้
//
// เป็นแค่ตัวช่วยกรอก ไม่ใช่รายการที่อนุญาต — เลือก "อื่นๆ" แล้วพิมพ์เองได้ทุกประเทศ
const EXPORT_LICENSE_COUNTRIES = ['INDONESIA', 'MALAYSIA'];

// ค่าพิเศษของตัวเลือก "พิมพ์เลขที่เอง" — ไม่ใช่ค่าที่บันทึกจริง ใช้สลับเป็นช่องพิมพ์เท่านั้น
const IMPORT_NO_OTHER = '__other__';

// ค่าพิเศษของตัวเลือก "อื่นๆ" ในช่องประเทศ — ใช้กติกาเดียวกับช่องเลขใบนำเข้า
const COUNTRY_OTHER = '__other_country__';

function AddExportLicenseModal({
  options,
  countryChoices = [],
  onClose,
  onSaved
}) {
  const [importNo, setImportNo] = useState('');
  // เลือก "พิมพ์เลขที่เอง" ค้างอยู่หรือเปล่า — เก็บแยกจากค่าเลขที่ใบนำเข้า
  // ดูจากค่าว่าอยู่ในรายการไหมอย่างเดียวไม่พอ เพราะตอนเพิ่งกดเลือก ช่องยังว่าง
  // แล้วมันจะเด้งกลับไปเป็นค่าว่างทันทีจนพิมพ์ไม่ได้สักตัว
  const [importOther, setImportOther] = useState(false);
  const [exportNo, setExportNo] = useState('');
  const [country, setCountry] = useState('');
  // เลือก "อื่นๆ" ในช่องประเทศค้างอยู่หรือเปล่า — เก็บแยกจากค่าประเทศด้วยเหตุผล
  // เดียวกับช่องเลขใบนำเข้า: ตอนเพิ่งกดเลือก ค่ายังว่าง ถ้าดูจากค่าอย่างเดียว
  // ช่องจะเด้งกลับไปเป็นรายการทันทีจนพิมพ์ไม่ได้สักตัว
  const [countryOther, setCountryOther] = useState(false);
  const [qty, setQty] = useState('');
  const [issueDate, setIssueDate] = useState('');
  const [expireDate, setExpireDate] = useState('');
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');

  // เดิมคิดวันหมดอายุอัตโนมัติจากวันที่ออกใบอย่างเดียว แก้เองไม่ได้
  // ตอนนี้ยังเติมค่าที่คิดตามกติกาปกติให้ทุกครั้งที่เปลี่ยนวันที่ออกใบ
  // (กติกาเดียวกับที่เมลแจ้งเตือนและหน้าเว็บใช้คิดวันหมดอายุของใบนำออกอยู่แล้ว)
  // แต่เปลี่ยนเป็นเลือกวันที่เองได้ ไว้รองรับใบที่อายุไม่ตรงกับกติกาปกติ
  useEffect(() => {
    if (!issueDate) {
      setExpireDate('');
      return;
    }
    const d = addMonthsClamped(issueDate, EXPORT_LICENSE_VALIDITY_MONTHS);
    setExpireDate(d ? ymd(d) : '');
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [issueDate]);

  // รายการใบนำเข้าที่มีอยู่แล้วให้เลือก ต่อท้ายด้วยตัวเลือก "พิมพ์เลขที่เอง"
  // เผื่อใบที่ยังไม่เคยอัปไฟล์หรือกรอกไว้ในระบบมาก่อน
  const importOptions = useMemo(() => [...options.map(o => ({
    value: o.importLicenseNo,
    label: o.importLicenseNo
  })), {
    value: IMPORT_NO_OTHER,
    label: 'อื่นๆ'
  }], [options]);

  // ประเทศเลือกได้อิสระ ไม่ได้ขึ้นกับใบนำเข้าที่เลือก และไม่จำกัดแค่ตัวเลือกที่ขึ้นให้
  //
  // ต่อท้ายด้วย "อื่นๆ" เผื่อใบอนุญาตที่ไปประเทศที่สาม ซึ่งเดิมเพิ่มเข้าระบบไม่ได้เลย
  // ต้องรอแก้โค้ดก่อน (ไฟล์ Excel ที่อัปเข้ามาไม่เคยถูกจำกัดแบบนั้น ด่านเดิมจึงกัน
  // แค่คนที่กรอกมือ ทั้งที่สองทางเขียนลงตารางเดียวกัน)
  const countryOptions = useMemo(() => {
    const list = countryChoices.length > 0 ? countryChoices : EXPORT_LICENSE_COUNTRIES;
    return [...list.map(c => ({
      value: c,
      label: countryLabel(c) || c
    })), {
      value: COUNTRY_OTHER,
      label: 'อื่นๆ'
    }];
  }, [countryChoices]);

  // ตรวจทุกช่องพร้อมกัน ไม่ใช่หยุดที่ช่องแรกที่ผิด
  // คนจะได้เห็นทีเดียวว่าต้องกรอกอะไรบ้าง ไม่ต้องกดบันทึกทีละรอบ
  //
  // จำนวนกรอกเองตามจริง เช็คแค่ว่าต้องมากกว่า 0 ไม่ได้เทียบกับโควต้าใบนำเข้าอีกแล้ว
  const errors = useMemo(() => {
    const n = Number(qty);
    const e = {};
    if (!importNo.trim()) e.importNo = 'กรุณาเลือกหรือกรอกเลขที่ใบอนุญาตนำเข้า';
    if (!exportNo.trim()) e.exportNo = 'กรุณากรอกเลขที่ใบอนุญาตนำออก';
    if (!country.trim()) e.country = countryOther ? 'กรุณากรอกชื่อประเทศปลายทาง' : 'กรุณาเลือกประเทศปลายทาง';
    // กันค่าที่ไม่มีความหมาย (ตัวเลขล้วน "-" "123") เหมือนที่ backend ตรวจ
    else if (!/\p{L}/u.test(country)) e.country = 'ประเทศปลายทางต้องเป็นชื่อประเทศ';
    if (!qty.trim() || !Number.isFinite(n) || n <= 0) e.qty = 'กรุณากรอกจำนวนให้มากกว่า 0';
    if (!issueDate) e.issueDate = 'กรุณาเลือกวันที่ออกใบอนุญาต';
    if (!expireDate) e.expireDate = 'กรุณาเลือกวันหมดอายุ';else if (issueDate && expireDate < issueDate) e.expireDate = 'วันหมดอายุต้องไม่ก่อนวันที่ออกใบอนุญาต';
    return e;
  }, [importNo, exportNo, country, countryOther, qty, issueDate, expireDate]);

  // ขึ้นเตือนหลังกดบันทึกครั้งแรกเท่านั้น
  // ขึ้นตั้งแต่เปิดฟอร์มมาจะเป็นแดงทั้งหน้าทั้งที่เขายังไม่ได้เริ่มกรอก
  const [tried, setTried] = useState(false);
  const shown = tried ? errors : {};

  const submit = async e => {
    e.preventDefault();
    setError('');
    setTried(true);
    if (Object.keys(errors).length > 0) return;
    const n = Number(qty);
    setSaving(true);
    try {
      await createLicenseExport({
        importLicenseNo: importNo.trim(),
        exportLicenseNo: exportNo.trim(),
        country: country.trim(),
        qty: n,
        issueDate,
        expireDate
      });
      toastSuccess('เพิ่มใบอนุญาตนำออกแล้ว');
      onSaved();
    } catch (err) {
      setError(err?.message || 'บันทึกไม่สำเร็จ');
    } finally {
      setSaving(false);
    }
  };
  return <ModalShell title="เพิ่มใบอนุญาตนำออก" subtitle="Add Export License" icon={<DocumentTextIcon className="size-7" />} onClose={onClose} wide>
      <form className="elp-form" onSubmit={submit}>
        <FormRow n="1" icon={<DocumentTextIcon className="size-5" />} label="เลขที่ใบอนุญาตนำเข้า" required error={shown.importNo}>
          <div className="ail-dest">
            <SelectField value={importOther ? IMPORT_NO_OTHER : importNo} onChange={v => {
            if (v === IMPORT_NO_OTHER) {
              setImportOther(true);
              setImportNo('');
              return;
            }
            setImportOther(false);
            setImportNo(v);
          }} options={importOptions} searchable placeholder="ค้นหา / เลือก Import License No." searchPlaceholder="พิมพ์เลขที่ใบอนุญาตนำเข้า..." />

            {/* ช่องพิมพ์เองโผล่มาใต้รายการ ไม่ได้วางคู่กัน
                เพราะมันเป็นผลของตัวเลือกด้านบน ไม่ใช่ช่องที่ต้องกรอกคู่กันทั้งสองช่อง */}
            {importOther && <input className="elp-input" value={importNo} onChange={e => setImportNo(e.target.value)} maxLength={60} autoFocus />}
          </div>
        </FormRow>

        <FormRow n="2" icon={<PencilSquareIcon className="size-5" />} label="เลขที่ใบอนุญาตนำออก" required error={shown.exportNo}>
          <input type="text" className="elp-input" value={exportNo} onChange={e => setExportNo(e.target.value)} maxLength={60} />
        </FormRow>

        <FormRow n="3" icon={<GlobeAltIcon className="size-5" />} label="ประเทศ" required error={shown.country}>
          {/* ช่องพิมพ์เองโผล่มาใต้รายการ ไม่ได้วางคู่กัน — วางคู่กันเหมือนบอกว่า
              ต้องกรอกทั้งสองช่อง ทั้งที่ช่องล่างเป็นผลของตัวเลือกด้านบน
              (กติกาเดียวกับช่องเลขที่ใบอนุญาตนำเข้าด้านบน) */}
          <div className="ail-dest">
            <SelectField value={countryOther ? COUNTRY_OTHER : country} onChange={v => {
            if (v === COUNTRY_OTHER) {
              setCountryOther(true);
              setCountry('');
              return;
            }
            setCountryOther(false);
            setCountry(v);
          }} options={countryOptions} placeholder="เลือกประเทศ" />

            {countryOther && <input className="elp-input" value={country} onChange={e => setCountry(e.target.value)} maxLength={120} autoFocus />}
          </div>
        </FormRow>

        <FormRow n="4" icon={<CubeIcon className="size-5" />} label="จำนวน" required error={shown.qty}>
          <input type="number" className="elp-input elp-input-num" value={qty} onChange={e => setQty(e.target.value)} min="1" step="1" />
        </FormRow>

        {/* วันที่สองช่องเรียงลงมาเหมือนช่องอื่น ไม่ได้จับคู่กันเป็นสองคอลัมน์
            จับคู่แล้วมันต้องสลับไปวางหัวข้อไว้บนช่อง ช่องเลยเริ่มที่ขอบซ้ายสุด
            ไปจบคนละแนวกับสี่ช่องบน ทั้งที่อยู่ฟอร์มเดียวกัน */}
        <FormRow n="5" icon={<CalendarDaysIcon className="size-5" />} label="วันที่ออกใบอนุญาต" required error={shown.issueDate}>
          <DatePickerField value={issueDate} onChange={setIssueDate} placeholder="เลือกวันที่" />
        </FormRow>

        {/* วันหมดอายุเติมค่าที่คิดจากวันที่ออกใบให้อัตโนมัติเป็นค่าตั้งต้น
            (กติกาเดียวกับที่เมลแจ้งเตือนและหน้าเว็บใช้อยู่แล้ว) แต่แก้เป็นวันอื่นเองได้
            เผื่อใบจริงอายุไม่ตรงกับกติกาปกติ */}
        <FormRow n="6" icon={<CalendarDaysIcon className="size-5" />} label="วันหมดอายุ" required error={shown.expireDate}>
          <DatePickerField value={expireDate} onChange={setExpireDate} min={issueDate || undefined} placeholder="เลือกวันที่" />
        </FormRow>

        {error && <p className="form-error elp-form-error" role="alert">{error}</p>}

        <div className="elp-modal-actions">
          <button type="button" className="elp-btn-cancel" onClick={onClose} disabled={saving}>
            <XMarkIcon className="size-5" /> ยกเลิก
          </button>
          <button type="submit" className="elp-btn-save" disabled={saving}>
            <CheckCircleIcon className="size-5" /> {saving ? 'กำลังบันทึก...' : 'บันทึก'}
          </button>
        </div>
      </form>
    </ModalShell>;
}

// ---------------------------------------------------------------------------
// ฟอร์มต่ออายุ
//
// ต่ออายุ = ออกใบนำออกฉบับใหม่ต่อจากฉบับเดิมในสายประเทศเดิม จึงไม่ให้แก้
// ใบนำเข้าและประเทศ — สองค่านั้นยกมาจากใบเดิมและแสดงให้ดูเฉย ๆ
// กรอกแค่เลขใบฉบับใหม่กับช่วงวันที่
// ---------------------------------------------------------------------------

function RenewExportLicenseModal({
  branch,
  onClose,
  onSaved
}) {
  const r = branch.row;
  const [exportNo, setExportNo] = useState('');
  const [issueDate, setIssueDate] = useState('');
  const [expireDate, setExpireDate] = useState('');
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');

  // ต่ออายุคือการออกใบใหม่ อายุใบจึงเติมค่าตั้งต้นแบบเดียวกับฟอร์มเพิ่มใบ
  // (กติกาเดียวกับที่เมลแจ้งเตือนและหน้าเว็บใช้คิดวันหมดอายุของใบนำออกอยู่แล้ว)
  // แต่เปลี่ยนเป็นเลือกวันที่เองได้ ไว้รองรับใบที่อายุไม่ตรงกับกติกาปกติ
  useEffect(() => {
    if (!issueDate) {
      setExpireDate('');
      return;
    }
    const d = addMonthsClamped(issueDate, EXPORT_LICENSE_VALIDITY_MONTHS);
    setExpireDate(d ? ymd(d) : '');
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [issueDate]);

  const submit = async e => {
    e.preventDefault();
    setError('');
    if (!exportNo.trim()) return setError('กรุณากรอกเลขที่ใบอนุญาตนำออกฉบับใหม่');
    if (!issueDate) return setError('กรุณาเลือกวันที่ออกใบอนุญาต');
    if (!expireDate) return setError('กรุณาเลือกวันหมดอายุ');
    if (expireDate < issueDate) return setError('วันหมดอายุต้องไม่ก่อนวันที่ออกใบอนุญาต');
    setSaving(true);
    try {
      await renewLicenseExport(r.ID, {
        exportLicenseNo: exportNo.trim(),
        issueDate,
        expireDate
      });
      toastSuccess('ต่ออายุแล้ว');
      onSaved();
    } catch (err) {
      setError(err?.message || 'ต่ออายุไม่สำเร็จ');
    } finally {
      setSaving(false);
    }
  };
  return <ModalShell title="ต่ออายุใบอนุญาตนำออก" subtitle="Renew Export License" icon={<ArrowPathIcon className="size-7" />} onClose={onClose}>
      <form className="elp-form" onSubmit={submit}>
        <section className="elp-old">
          <h4 className="elp-section-title">
            <DocumentTextIcon className="size-5" /> ข้อมูลใบอนุญาตเดิม
          </h4>
          <dl className="elp-old-grid">
            <div className="elp-old-row">
              <dt>เลขที่ใบอนุญาตนำเข้า</dt>
              <dd className="elp-old-strong">{r.ImportLicenseNo || DASH}</dd>
            </div>
            <div className="elp-old-row">
              <dt>ประเทศ</dt>
              <dd><CountryTag country={r.Country} dash={DASH} /></dd>
            </div>
            <div className="elp-old-row">
              <dt>เลขที่ใบอนุญาตนำออก (เดิม)</dt>
              <dd className="elp-old-strong">{r.ExportLicenseNo || DASH}</dd>
            </div>
            <div className="elp-old-row">
              <dt>วันหมดอายุ (เดิม)</dt>
              <dd>{formatThaiDate(r.ExpireDate) || DASH}</dd>
            </div>
            <div className="elp-old-row">
              <dt>สถานะปัจจุบัน</dt>
              <dd><StatusBadge status={r.Status} daysLeft={r.DaysLeft} inline /></dd>
            </div>
          </dl>
        </section>

        <section className="elp-new">
          <h4 className="elp-section-title">
            <PencilSquareIcon className="size-5" /> ข้อมูลการต่ออายุ
          </h4>

          <label className="elp-label" htmlFor="elp-renew-no">
            เลขที่ใบอนุญาตนำออก (ฉบับใหม่) <span className="elp-req">*</span>
          </label>
          <input id="elp-renew-no" type="text" className="elp-input" value={exportNo} onChange={e => setExportNo(e.target.value)} maxLength={60} autoFocus />

          <div className="elp-form-split elp-form-split-tight">
            <div className="elp-field">
              <label className="elp-label">
                วันที่ออกใบอนุญาต <span className="elp-req">*</span>
              </label>
              <DatePickerField value={issueDate} onChange={setIssueDate} placeholder="เลือกวันที่" />
            </div>
            <div className="elp-field">
              <label className="elp-label">
                วันหมดอายุ <span className="elp-req">*</span>
              </label>

              {/* เติมค่าตั้งต้นจากวันที่ออกใบให้แบบเดียวกับฟอร์มเพิ่มใบ (ระบบคิดให้อัตโนมัติ)
                  แต่ยังเป็นช่องเลือกวันที่ แก้เป็นวันอื่นเองได้ ไม่ต้องกรอกวันที่ออกใบก่อนถึงจะเลือกได้ */}
              <DatePickerField value={expireDate} onChange={setExpireDate} min={issueDate || undefined} placeholder="เลือกวันที่" />
            </div>
          </div>

        </section>

        {error && <p className="form-error elp-form-error" role="alert">{error}</p>}

        <div className="elp-modal-actions">
          <button type="button" className="elp-btn-cancel" onClick={onClose} disabled={saving}>
            <XMarkIcon className="size-5" /> ยกเลิก
          </button>
          <button type="submit" className="elp-btn-save" disabled={saving}>
            <CheckCircleIcon className="size-5" /> {saving ? 'กำลังบันทึก...' : 'บันทึกการต่ออายุ'}
          </button>
        </div>
      </form>
    </ModalShell>;
}

// ---------------------------------------------------------------------------
// หน้าต่างรายละเอียด — สองแท็บในที่เดียว
//
//   รายละเอียด        อ่านก่อน กดแก้ไขค่อยเปลี่ยนเป็นช่องกรอก
//   ประวัติการต่ออายุ  กางทั้งโซ่ของสายประเทศนี้ ตั้งแต่ใบแรกถึงใบที่ใช้อยู่
//
// ประวัติอยู่ตรงนี้เพราะคนเปิดมาดูใบไหน ก็อยากรู้ประวัติของใบนั้น
// ถ้าแยกไปอีกแท็บข้างนอก ต้องจำเลขใบแล้วเดินไปหาใหม่
//
// ใบนำเข้ากับประเทศแก้ไม่ได้ เพราะสองค่านั้นเป็นตัวบอกว่าใบนี้อยู่สายไหน
// ถ้าแก้ได้ ใบจะย้ายสายเงียบ ๆ แล้วยอดคงเหลือของสายเดิมกับสายใหม่จะเพี้ยนทั้งคู่
// ถ้ากรอกผิดสาย ให้ลบแล้วเพิ่มใหม่ จะเห็นชัดกว่าว่าเกิดอะไรขึ้น
// ---------------------------------------------------------------------------

function ExportLicenseDetailModal({
  branch,
  closed = false,
  closeInfo = null,
  onClose,
  onSaved,
  onDeleted
}) {
  const r = branch.row;
  const chain = branch.chain || [r];

  const [tab, setTab] = useState('detail');

  // ประวัติการตัดสต็อกของใบนี้ — ย้ายมาจากหน้า Stock IT Controller เดิม
  // อยู่ในรายละเอียดของใบที่ถูกตัด จะได้ไม่ต้องสลับหน้าไปหาว่าใบนี้ตัดอะไรไปบ้าง
  //
  // กางทั้งสาย ไม่ใช่แค่ใบที่กำลังเปิดดู เพราะประวัติผูกกับ "ใบที่ถูกตัด"
  // ของที่ตัดไปก่อนต่ออายุจึงผูกกับใบเก่า ไม่ใช่ใบปัจจุบันที่ตารางแสดงอยู่
  // ของเดิมกรองด้วย id ของใบปัจจุบันใบเดียว พอต่ออายุไปแล้วแท็บนี้จะว่างเปล่า
  // ทั้งที่ตัดไปจริงหลายรายการ แก้หรือยกเลิกรายการเหล่านั้นก็ทำไม่ได้เลย
  const [cuts, setCuts] = useState([]);

  // ลำดับใบในสาย ใช้เรียงประวัติให้ไล่จากใบแรกลงมา และบอกว่ารายการนี้ตัดจากใบไหน
  //
  // คิดจาก "สายเขียนเป็นข้อความ" ไม่ใช่จากตัว array ตรง ๆ เพราะ chain เป็น array
  // ที่สร้างใหม่ได้ทุกรอบที่ render (branch.chain || [r]) ถ้าผูก useMemo ไว้กับตัว
  // array ค่าที่ได้จะเป็นของใหม่ทุกรอบ loadCuts ก็ใหม่ตาม แล้ว useEffect จะยิง API
  // วนไม่หยุด ข้อความเทียบกันด้วยค่า จึงนิ่งเมื่อสายไม่เปลี่ยน
  const chainKey = chain.map(c => c.ID).join(',');
  const chainOrder = useMemo(() => {
    const at = new Map();
    (chainKey ? chainKey.split(',') : []).forEach((id, i) => at.set(Number(id), i));
    return at;
  }, [chainKey]);

  const loadCuts = useCallback(() => {
    const ids = new Set(chainKey ? chainKey.split(',').map(Number) : [r.ID]);
    getITControllerDeductions().then(res => {
      const mine = (res?.rows || []).filter(h => ids.has(h.RenewalID));
      // ไล่จากใบแรกของสายลงมา และภายในใบเดียวกันเรียงตามเวลาที่บันทึก
      mine.sort((a, b) => {
        const pa = chainOrder.get(a.RenewalID) ?? 0;
        const pb = chainOrder.get(b.RenewalID) ?? 0;
        if (pa !== pb) return pa - pb;
        return new Date(a.CreatedAt || 0) - new Date(b.CreatedAt || 0);
      });
      setCuts(mine);
    }).catch(() => setCuts([]));
  }, [chainKey, chainOrder, r.ID]);
  useEffect(() => {
    loadCuts();
  }, [loadCuts]);

  const undoCut = async h => {
    const ok = await confirmDelete({
      title: `ยกเลิกการตัดสต็อก ${h.InvoiceNo || ''}`.trim(),
      confirmText: 'ยกเลิกรายการ'
    });
    if (!ok) return;
    try {
      await deleteITControllerDeduction(h.ID);
      toastSuccess('คืนยอดแล้ว');
      onSaved();
    } catch (err) {
      toastError(err?.message || 'ยกเลิกไม่สำเร็จ');
    }
  };

  // รายการตัดสต็อกที่กำลังแก้ไข — เผื่อ user พิมพ์เลขที่/วันที่ Invoice
  // จำนวนที่ใช้ หรือหมายเลขเครื่องผิด
  //
  // ของเดิมแก้ไม่ได้เลย ต้องกดยกเลิกรายการ (ซึ่งลบประวัติทิ้ง) แล้วบันทึกใหม่ทั้งใบ
  const [editCut, setEditCut] = useState(null);

  const [editing, setEditing] = useState(false);
  const [exportNo, setExportNo] = useState(r.ExportLicenseNo || '');
  const [issueDate, setIssueDate] = useState(ymd(r.IssueDate));
  const [expireDate, setExpireDate] = useState(ymd(r.ExpireDate));
  const [note, setNote] = useState(r.Note || '');
  // จำนวนบนใบ (STOCK) — แก้ได้ เผื่อกรอกผิดตอนเพิ่มใบ หรือใบจริงออกมาไม่เท่าที่ขอ
  const [stock, setStock] = useState(String(r.Stock ?? ''));
  // ยอดคงเหลือตั้งต้น — กรอกได้เฉพาะใบเก่าที่ยังไม่เคยระบุไว้ (คงเหลือเป็น —)
  //
  // ใบที่ไม่มียอดคงเหลือ ตัดสต็อกไม่ได้เลย (ฝั่ง backend ปฏิเสธไว้ว่า "ใบนี้ไม่ได้ระบุ
  // ยอดคงเหลือไว้ จึงตัดสต็อกไม่ได้") ข้อมูลเก่าที่นำเข้ามาก่อนมีช่องนี้จึงค้างอยู่
  // ใช้งานต่อไม่ได้ ต้องเปิดให้ตั้งยอดตั้งต้นครั้งเดียว แล้วจากนั้นให้เดินตามการตัดเอง
  const [remain, setRemain] = useState('');
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');

  // นำออกไปแล้วกี่เครื่อง = จำนวนบนใบ - คงเหลือ
  // ตัวเลขนี้มี Invoice กำกับทุกครั้ง แก้จำนวนบนใบจึงไม่ทำให้มันขยับ
  const used = r.HasRemain ? Math.max(0, (r.Stock || 0) - (r.Remain || 0)) : 0;
  const stockNum = Number(stock) || 0;
  // ใบที่เคยระบุยอดคงเหลือแล้ว คงเหลือเดินตามจำนวนที่กรอก จึงเป็นช่องอ่านอย่างเดียว
  // (พิมพ์ทับได้เมื่อไหร่ ยอดคงเหลือจะหลุดจากประวัติการตัดทันที)
  // ใบเก่าที่ยังเป็น — ไม่มีประวัติให้เดินตาม จึงต้องให้กรอกเอง
  const canSetRemain = !r.HasRemain;
  const nextRemain = r.HasRemain ? stockNum - used : null;
  const remainNum = remain === '' ? null : Number(remain);

  // สายนี้เคยตัดไปแล้วกี่เครื่อง — ใช้เตือนคนกรอกว่าตัวเลขที่ต้องใส่คือยอด "ตอนนี้"
  // ไม่ใช่ยอดตั้งต้นของวันที่ออกใบ ไม่งั้นของที่ออกไปแล้วจะถูกนับกลับเข้ามาใหม่
  const cutsQty = cuts.reduce((n, h) => n + (Number(h.Qty) || 0), 0);

  const reset = () => {
    setExportNo(r.ExportLicenseNo || '');
    setIssueDate(ymd(r.IssueDate));
    setExpireDate(ymd(r.ExpireDate));
    setNote(r.Note || '');
    setStock(String(r.Stock ?? ''));
    setRemain('');
    setError('');
  };

  const submit = async e => {
    e.preventDefault();
    setError('');
    if (!exportNo.trim()) return setError('กรุณากรอกเลขที่ใบอนุญาตนำออก');
    if (issueDate && expireDate && expireDate < issueDate) {
      return setError('วันหมดอายุต้องไม่ก่อนวันที่ออกใบอนุญาต');
    }
    if (stockNum <= 0) return setError('กรุณากรอกจำนวนให้มากกว่า 0');
    // แก้ให้น้อยกว่าที่นำออกไปแล้วไม่ได้ ยอดคงเหลือจะติดลบทั้งที่ไม่มีใครตัดอะไรเพิ่ม
    // ของที่ออกไปแล้วต้องไปยกเลิกที่แท็บประวัติการตัดสต็อกก่อน
    if (r.HasRemain && stockNum < used) {
      return setError(`ใบนี้นำออกไปแล้ว ${used} เครื่อง แก้จำนวนให้น้อยกว่านั้นไม่ได้ — ยกเลิกรายการตัดสต็อกก่อน`);
    }
    // ยอดคงเหลือตั้งต้นของใบเก่า — เกินจำนวนบนใบไม่ได้ ของที่ไม่เคยนำเข้าจะโผล่มาเฉย ๆ
    if (canSetRemain && remainNum != null && remainNum > stockNum) {
      return setError(`คงเหลือต้องไม่เกินจำนวนบนใบ (${stockNum} เครื่อง)`);
    }
    setSaving(true);
    try {
      // ใบที่เคยระบุยอดคงเหลือแล้ว ส่งแต่ stock ไม่ส่ง remain — ปลายทางคิดคงเหลือใหม่
      // จากส่วนต่างเอง (คงเหลือ = จำนวนที่กรอก - ที่นำออกไปแล้ว) ถ้าส่ง remain ไปทับด้วย
      // ตัวเลขบนจอตอนกรอกจะชนะยอดจริงที่อาจมีคนตัดไปแล้วระหว่างนั้น
      //
      // ส่ง remain เฉพาะใบเก่าที่ยังไม่เคยระบุไว้ และเฉพาะรอบที่คนกรอกมาจริง
      // เป็นการตั้งยอดตั้งต้นครั้งเดียว หลังจากนั้นช่องนี้จะกลับไปล็อกเหมือนใบอื่น
      const payload = {
        exportLicenseNo: exportNo.trim(),
        issueDate,
        expireDate,
        stock: String(stockNum),
        note
      };
      if (canSetRemain && remainNum != null) payload.remain = String(remainNum);
      await updateLicenseRenewal(r.ID, payload);
      toastSuccess('บันทึกแล้ว');
      // แก้จำนวนบนใบแล้ว ยอดคงเหลือเดินตามส่วนต่าง ประวัติการตัดสต็อกจึงต้องโหลดใหม่
      // ไม่งั้นคอลัมน์คงเหลือในแท็บประวัติยังค้างตัวเลขชุดก่อนแก้อยู่ทั้งตาราง
      loadCuts();
      onSaved();
    } catch (err) {
      setError(err?.message || 'บันทึกไม่สำเร็จ');
    } finally {
      setSaving(false);
    }
  };

  const remove = async () => {
    const ok = await confirmDelete({
      title: `ลบรายการ ${r.ExportLicenseNo || ''}`.trim(),
      confirmText: 'ลบ'
    });
    if (!ok) return;
    try {
      // ปลายทางอาจเก็บแถวไว้แทนการลบ เมื่อแถวนี้เป็นร่องรอยสุดท้ายของใบนำเข้า
      // ข้อความที่ส่งกลับมาบอกว่าเก็บใบไหนไว้ จึงแสดงตามนั้น ไม่ทับด้วยคำว่า "ลบแล้ว"
      const res = await deleteLicenseRenewal(r.ID);
      toastSuccess(res?.message || 'ลบแล้ว');
      onDeleted();
    } catch (err) {
      setError(err?.message || 'ลบไม่สำเร็จ');
    }
  };

  return <ModalShell title="รายละเอียดใบอนุญาตนำออก" subtitle="Export License Detail" icon={<DocumentTextIcon className="size-7" />} onClose={onClose} wide>
      <nav className="elp-tabs" aria-label="ส่วนของใบอนุญาต">
        <button type="button" className={`elp-tab ${tab === 'detail' ? 'is-active' : ''}`} aria-current={tab === 'detail' ? 'true' : undefined} onClick={() => setTab('detail')}>
          <InformationCircleIcon className="size-5" /> รายละเอียด
        </button>
        <button type="button" className={`elp-tab ${tab === 'history' ? 'is-active' : ''}`} aria-current={tab === 'history' ? 'true' : undefined} onClick={() => setTab('history')}>
          <ClockIcon className="size-5" /> ประวัติการต่ออายุ
          {chain.length > 1 && <span className="elp-tab-count">{chain.length}</span>}
        </button>
        <button type="button" className={`elp-tab ${tab === 'cuts' ? 'is-active' : ''}`} aria-current={tab === 'cuts' ? 'true' : undefined} onClick={() => setTab('cuts')}>
          <CubeIcon className="size-5" /> ประวัติการตัดสต็อก
          {cuts.length > 0 && <span className="elp-tab-count">{cuts.length}</span>}
        </button>
      </nav>

      {tab === 'history' && <RenewalHistory chain={chain} currentId={r.ID} />}

      {tab === 'cuts' && <div className="elp-form">
          <section className="elp-panel">
            {cuts.length === 0 ? <p className="sic-detail-empty">ยังไม่เคยตัดสต็อกจากใบในสายนี้</p> : <div className="elp-table-wrap">
                <table className="elp-table sic-table">
                  <thead>
                    <tr>
                      <th className="elp-col-no">ลำดับ</th>
                      <th>เลขที่ Invoice</th>
                      <th>วันที่ Invoice</th>
                      {/* ตัดจากใบไหน — สายหนึ่งสายมีหลายใบ ของที่ตัดก่อนต่ออายุ
                          ผูกอยู่กับใบเก่า เลขใบในช่องนี้จึงเป็นตัวบอกว่าตัดจากใบไหน */}
                      <th>ตัดจากใบนำออก</th>
                      <th className="elp-col-num">จำนวนที่ใช้</th>
                      <th className="elp-col-num">คงเหลือ</th>
                      <th className="sic-col-undo"></th>
                    </tr>
                  </thead>
                  <tbody>
                    {cuts.map((h, i) => {
                  const list = unitsOf(h);
                  const note = String(h.Remark || '').trim();
                  return <Fragment key={h.ID}>
                          <tr className={list.length > 0 ? 'sic-cut-row' : ''}>
                            <td className="elp-col-no">{i + 1}</td>
                            <td><span className="elp-lic elp-lic-export">{h.InvoiceNo || DASH}</span></td>
                            <td className="elp-date">{formatThaiDate(h.InvoiceDate) || DASH}</td>
                            {/* เลขใบที่ถูกตัดอย่างเดียว ไม่ต้องมีป้ายบอกลำดับใบในสาย
                                (ใบแรก / ต่อครั้งที่ n / ใบปัจจุบัน) — เลขใบบอกอยู่แล้ว
                                ว่าตัดจากใบไหน ป้ายซ้อนมาอีกชั้นทำให้ช่องรกเปล่า ๆ */}
                            <td>
                              <span className="elp-lic elp-lic-import">{h.ExportLicenseNo || DASH}</span>
                            </td>
                            <td className="elp-col-num">{h.Qty}</td>
                            <td className="elp-col-num">{h.BalanceAfter}</td>
                            <td className="sic-col-undo">
                              <div className="sic-cut-acts">
                                <button type="button" className="sic-undo sic-edit" title="แก้ไขรายการนี้" aria-label="แก้ไขรายการนี้" onClick={() => setEditCut(h)}>
                                  <PencilSquareIcon className="size-4" />
                                </button>
                                <button type="button" className="sic-undo" title="ยกเลิกรายการนี้และคืนยอด" aria-label="ยกเลิกรายการนี้และคืนยอด" onClick={() => undoCut(h)}>
                                  <TrashIcon className="size-4" />
                                </button>
                              </div>
                            </td>
                          </tr>

                          {/* หมายเลขเครื่องอยู่บรรทัดใต้แถว ไม่ใช่คอลัมน์ของตัวเอง
                              ตัดครั้งเดียวได้หลายสิบเครื่อง ใส่เป็นคอลัมน์จะดันตารางจนล้นกรอบ */}
                          {list.length > 0 && <tr className={'sic-cut-sub' + (note ? ' sic-cut-sub-tight' : '')}>
                              <td colSpan={7}>
                                <span className="sic-cut-sub-label">หมายเลขเครื่อง</span>
                                {list.map(no => <span className="sic-cut-unit" key={no}>{no}</span>)}
                              </td>
                            </tr>}

                          {/* หมายเหตุที่กรอกตอนตัดสต็อก — เก็บไว้ตั้งแต่แรกแต่ไม่เคยแสดง
                              คนกรอกว่าตัดเพราะอะไรแล้วหาอ่านไม่เจอ เท่ากับกรอกทิ้ง
                              วางใต้หมายเลขเครื่อง เพราะทั้งสองอย่างเป็นรายละเอียดของการตัดครั้งนั้น */}
                          {note && <tr className="sic-cut-sub sic-cut-note">
                              <td colSpan={7}>
                                <span className="sic-cut-sub-label">หมายเหตุ</span>
                                <span className="sic-cut-note-text">{note}</span>
                              </td>
                            </tr>}
                        </Fragment>;
                })}
                  </tbody>
                </table>
              </div>}
          </section>

          <div className="elp-modal-actions">
            <button type="button" className="elp-btn-cancel" onClick={onClose}>
              <XMarkIcon className="size-5" /> ปิด
            </button>
          </div>

          {/* ยอดคงเหลือส่งไปด้วย กล่องแก้ไขต้องรู้ว่าเพิ่มจำนวนได้ถึงเท่าไหร่
              (คืนยอดเดิมของรายการนี้ก่อนแล้วหักใหม่ จึงตัดได้ถึง remain + Qty เดิม) */}
          {editCut && <EditDeductionModal row={editCut} remain={r.HasRemain ? r.Remain || 0 : 0} onClose={() => setEditCut(null)} onSaved={async () => {
        loadCuts();
        await onSaved();
      }} />}
        </div>}

      {tab === 'detail' && !editing && <div className="elp-form">
          <section className="elp-panel">
            <div className="elp-panel-head">
              <h4 className="elp-section-title">
                <DocumentTextIcon className="size-5" /> ข้อมูลใบอนุญาต
              </h4>
              <button type="button" className="elp-btn-row" onClick={() => setEditing(true)}>
                <PencilSquareIcon className="size-4" /> แก้ไข
              </button>
            </div>

            <dl className="elp-read">
              <ReadRow label="เลขที่ใบอนุญาตนำเข้า">
                <span className="elp-read-code">{r.ImportLicenseNo || DASH}</span>
              </ReadRow>
              <ReadRow label="ประเทศ">
                <CountryTag country={r.Country} dash={DASH} />
              </ReadRow>
              <ReadRow label="เลขที่ใบอนุญาตนำออก">
                <span className="elp-read-code elp-read-key">{r.ExportLicenseNo || DASH}</span>
              </ReadRow>
              <ReadRow label="วันที่ออกใบอนุญาต">{formatThaiDate(r.IssueDate) || DASH}</ReadRow>
              <ReadRow label="วันหมดอายุ">{formatThaiDate(r.ExpireDate) || DASH}</ReadRow>
              <ReadRow label="สถานะ">
                <StatusBadge status={closed ? 'CLOSED' : r.Status} daysLeft={r.DaysLeft} inline />
              </ReadRow>

              {/* เหตุผลที่อนุมัติปิดใบ — เก็บไว้ตั้งแต่แรกแต่ไม่เคยแสดงที่ไหน
                  อ่านได้แค่ตอนเอาเมาส์ไปชี้ไอคอนในตาราง ซึ่งแตะบนมือถือไม่ได้
                  วางต่อจากสถานะ เพราะมันคือคำอธิบายว่าทำไมสถานะถึงเป็นนำออกแล้ว */}
              {closeInfo?.note && <ReadRow label="เหตุผลอนุมัติปิดใบ">
                  <span className="elp-close-note">{closeInfo.note}</span>
                  {(closeInfo.closedBy || closeInfo.closedAt) && <span className="elp-close-by">
                      ปิดโดย {closeInfo.closedBy || 'ไม่ระบุ'}
                      {closeInfo.closedAt ? ` · ${formatThaiDate(closeInfo.closedAt)}` : ''}
                    </span>}
                </ReadRow>}
              <ReadRow label="จำนวน">{r.Stock ?? DASH} เครื่อง</ReadRow>
              <ReadRow label="คงเหลือ">{r.HasRemain ? `${r.Remain} เครื่อง` : DASH}</ReadRow>
              {r.Note && <ReadRow label="หมายเหตุ">{r.Note}</ReadRow>}
            </dl>

          </section>

          {error && <p className="form-error elp-form-error" role="alert">{error}</p>}

          <div className="elp-modal-actions elp-modal-actions-split">
            <button type="button" className="elp-btn-danger" onClick={remove}>
              <TrashIcon className="size-4" /> ลบรายการนี้
            </button>
            <span className="elp-actions-gap" />
            <button type="button" className="elp-btn-cancel" onClick={onClose}>
              <XMarkIcon className="size-5" /> ปิด
            </button>
          </div>
        </div>}

      {tab === 'detail' && editing && <form className="elp-form" onSubmit={submit}>
          <section className="elp-panel">
            <h4 className="elp-section-title">
              <PencilSquareIcon className="size-5" /> แก้ไขข้อมูล
            </h4>

            <div className="elp-field">
              <label className="elp-label" htmlFor="elp-dt-no">
                เลขที่ใบอนุญาตนำออก <span className="elp-req">*</span>
              </label>
              <input id="elp-dt-no" type="text" className="elp-input" value={exportNo} onChange={e => setExportNo(e.target.value)} maxLength={60} autoFocus />
            </div>

            {/* จำนวนแก้ได้ ส่วนคงเหลือเดินตามให้เอง
                ของเดิมล็อกทั้งคู่ กรอกจำนวนผิดตอนเพิ่มใบจึงต้องลบใบแล้วเพิ่มใหม่
                ซึ่งลบประวัติการตัดสต็อกของใบนั้นทิ้งไปด้วย ทั้งที่ของออกไปจริงแล้ว */}
            <div className="elp-form-split elp-form-split-tight">
              <div className="elp-field">
                <label className="elp-label" htmlFor="elp-dt-stock">
                  จำนวน <span className="elp-req">*</span>
                </label>
                <input id="elp-dt-stock" type="text" inputMode="numeric" className={'elp-input' + (r.HasRemain && stockNum < used ? ' is-over' : '')} value={stock} onChange={e => setStock(e.target.value.replace(/[^0-9]/g, ''))} maxLength={6} />
              </div>
              {/* ใบเก่าที่คงเหลือยังเป็น — เปิดให้กรอกยอดตั้งต้นได้ครั้งเดียว
                  ใบที่ระบุยอดไว้แล้วยังล็อกเหมือนเดิม เพราะยอดต้องเดินตามประวัติการตัด */}
              {canSetRemain ? <div className="elp-field">
                  <label className="elp-label" htmlFor="elp-dt-remain">คงเหลือ</label>
                  <input id="elp-dt-remain" type="text" inputMode="numeric" className={'elp-input' + (remainNum != null && remainNum > stockNum ? ' is-over' : '')} value={remain} onChange={e => setRemain(e.target.value.replace(/[^0-9]/g, ''))} maxLength={6} placeholder={DASH} />
                </div> : <div className="elp-field">
                  <label className="elp-label">
                    คงเหลือ <LockTag />
                  </label>
                  <span className="elp-locked">{nextRemain == null ? DASH : nextRemain}</span>
                </div>}
            </div>

            {/* เหลือไว้แค่คำเตือนตอนสายนี้มีประวัติการตัดอยู่แล้ว ซึ่งถ้าไม่บอก
                คนจะกรอกยอดของวันที่ออกใบ แล้วของที่ออกไปแล้วถูกนับกลับเข้าคลัง
                ส่วนคำอธิบายว่าทำไมช่องนี้ถึงกรอกได้ เอาออกตามที่ผู้ใช้ขอ */}
            {canSetRemain && cutsQty > 0 && <p className="elp-field-hint">
                <span className="elp-field-hint-bad">สายนี้มีประวัติตัดไปแล้ว {cutsQty} เครื่อง อย่านับกลับเข้ามา</span>
              </p>}

            {/* เหลือไว้แค่คำเตือนตอนกรอกน้อยกว่าที่นำออกไปแล้ว ซึ่งกดบันทึกไม่ผ่าน
                ส่วนคำอธิบายว่าคงเหลือคิดจากอะไร เอาออกตามที่ผู้ใช้ขอ */}
            {r.HasRemain && stockNum < used && <p className="elp-field-hint">
                <span className="elp-field-hint-bad">แก้ให้น้อยกว่า {used} ไม่ได้ ต้องยกเลิกรายการตัดสต็อกก่อน</span>
              </p>}


            <div className="elp-form-split elp-form-split-tight">
              <div className="elp-field">
                <label className="elp-label">วันที่ออกใบอนุญาต</label>
                <DatePickerField value={issueDate} onChange={setIssueDate} placeholder="เลือกวันที่" />
              </div>
              <div className="elp-field">
                <label className="elp-label">วันหมดอายุ</label>
                <DatePickerField value={expireDate} onChange={setExpireDate} min={issueDate || undefined} placeholder="เลือกวันที่" />
              </div>
            </div>

            <div className="elp-field elp-field-gap">
              <label className="elp-label" htmlFor="elp-dt-note">หมายเหตุ</label>
              <textarea id="elp-dt-note" className="elp-input elp-textarea" value={note} onChange={e => setNote(e.target.value)} rows={2} maxLength={500} />
            </div>
          </section>

          {error && <p className="form-error elp-form-error" role="alert">{error}</p>}

          <div className="elp-modal-actions">
            <button type="button" className="elp-btn-cancel" onClick={() => {
          reset();
          setEditing(false);
        }} disabled={saving}>
              <XMarkIcon className="size-5" /> ยกเลิก
            </button>
            <button type="submit" className="elp-btn-save" disabled={saving || stockNum <= 0 || (r.HasRemain && stockNum < used) || (canSetRemain && remainNum != null && remainNum > stockNum)}>
              <CheckCircleIcon className="size-5" /> {saving ? 'กำลังบันทึก...' : 'บันทึก'}
            </button>
          </div>
        </form>}
    </ModalShell>;
}

// LockTag: รูปกุญแจข้างชื่อช่อง บอกว่าช่องนี้แก้ไม่ได้
//
// ไม่มีข้อความกำกับ จึงต้องมี title กับ aria-label ไว้ให้คนที่ใช้โปรแกรมอ่านหน้าจอ
// และคนที่เอาเมาส์ไปชี้ ยังรู้ได้ว่ากุญแจนี้หมายถึงอะไร
function LockTag() {
  return <span className="elp-lock-tag" title="แก้ไม่ได้" role="img" aria-label="แก้ไม่ได้">
      <LockClosedIcon className="size-4" />
    </span>;
}

// ReadRow: หนึ่งบรรทัดในโหมดอ่าน ป้ายซ้าย ค่าขวา คั่นด้วย :
export function ReadRow({
  label,
  children
}) {
  return <div className="elp-read-row">
      <dt>{label}</dt>
      <dd>{children}</dd>
    </div>;
}

// ---------------------------------------------------------------------------
// ประวัติการต่ออายุของสายประเทศนี้
//
// เรียงจากใบแรกลงมาถึงใบที่ใช้อยู่ ให้เห็นว่าโซ่เดินมาอย่างไร
// ใบที่ใช้อยู่ติดป้ายไว้ เพราะถ้าไม่ติด คนจะอ่านไม่ออกว่าบรรทัดไหนคือใบปัจจุบัน
// ---------------------------------------------------------------------------

function RenewalHistory({
  chain,
  currentId
}) {
  if (!chain.length) {
    return <p className="elp-history-empty">ไม่มีประวัติการต่ออายุ</p>;
  }
  return <div className="elp-history">
      <ol className="elp-history-list">
        {chain.map((row, i) => {
        const current = row.ID === currentId;
        return <li className={`elp-history-item ${current ? 'is-current' : ''}`} key={row.ID}>
              <span className="elp-history-marker" aria-hidden="true" />
              <div className="elp-history-body">
                <div className="elp-history-top">
                  <span className="elp-history-no">{row.ExportLicenseNo || DASH}</span>
                  {current ? <span className="elp-history-badge">ปัจจุบัน</span> : <span className="elp-history-round">ต่อครั้งที่ {i + 1}</span>}
                </div>
                <div className="elp-history-dates">
                  {formatThaiDate(row.IssueDate) || DASH} — {formatThaiDate(row.ExpireDate) || DASH}
                </div>
                {row.Note && <div className="elp-history-note">{row.Note}</div>}
              </div>
            </li>;
      })}
      </ol>
    </div>;
}

// ---- ชิ้นส่วนที่ใช้ร่วมกัน ----


// หมายเลขเครื่องของรายการตัดหนึ่งครั้ง
//
// แถวเก่าที่บันทึกไว้ก่อนระบบเก็บหมายเลขเครื่องจะไม่มีค่านี้ ต้องเผื่อไว้
function unitsOf(h) {
  try {
    const list = JSON.parse(h?.UnitsJSON || '[]');
    return Array.isArray(list) ? list.filter(Boolean) : [];
  } catch {
    return [];
  }
}

// ทำเลขให้เทียบกันได้ ตัดอักขระคั่นออกแล้วทำเป็นตัวพิมพ์ใหญ่
// ใช้กติกาเดียวกับฝั่ง backend เพราะเลขใบที่บันทึกตอนกดปิด
// กับเลขที่อยู่ในตารางอาจพิมพ์ช่องว่างหรือขีดไม่เหมือนกัน
const codeKey = v => String(v ?? '').toUpperCase().replace(/[^A-Z0-9]/g, '');

// วันนี้ในรูปแบบ YYYY-MM-DD สำหรับค่าเริ่มต้นของช่องวันที่
function todayYMD() {
  const d = new Date();
  const m = String(d.getMonth() + 1).padStart(2, '0');
  const day = String(d.getDate()).padStart(2, '0');
  return `${d.getFullYear()}-${m}-${day}`;
}

// หัวข้อย่อยในฟอร์ม ใช้ชุดเดียวกับฟอร์มตัดสต็อกเดิม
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

// ---------------------------------------------------------------------------
// ฟอร์มตัดสต็อก IT Controller
//
// เปิดจากปุ่มในแถว ใบอนุญาตนำออกจึงถูกกำหนดมาแล้ว ไม่ต้องให้เลือกซ้ำ
//
// กรอกสามช่อง: เลขที่ Invoice · วันที่ Invoice · จำนวน
// เลขที่ Invoice เป็น "เลขใหม่ของรอบที่จ่ายออก" ไม่ใช่เลขอินวอยซ์นำเข้าที่ติดมากับใบ
// จึงเป็นช่องพิมพ์เปล่า ไม่ได้เติมให้และไม่เอาไปค้นอะไรทั้งนั้น
//
// จำนวน + หมายเลขเครื่อง IT Controller ที่จ่ายออก พิมพ์เองได้ทั้งคู่ ไม่ผูกกับทะเบียนเครื่องที่ไหนแล้ว
// (ของเดิมบังคับติ๊กจากทะเบียนที่อัปไฟล์ไว้ล่วงหน้า ใบที่ยังไม่ได้อัปทะเบียนจึงตัดสต็อกไม่ได้เลย)
//
// - พิมพ์หมายเลขเครื่องไว้ (อย่างน้อย 1 แถว) → จำนวนเดินตามจำนวนแถวที่กรอกเสมอ ช่องจำนวนจึงอ่านอย่างเดียว
//   ให้พิมพ์ทับได้เมื่อไหร่ จำนวนกับรายการเครื่องจะหลุดจากกันทันที (ตัดไป 3 แต่รู้จักเครื่องแค่ 2 ตัว)
// - ไม่พิมพ์หมายเลขเครื่องเลย (เว้นว่างได้ทั้งหมด ไม่บังคับ) → ใช้ตัวเลขที่พิมพ์เองในช่องจำนวนแทน
//   เผื่อใบที่ยังไม่รู้หมายเลขเครื่องแน่ชัด หรือไม่สะดวกไล่กรอกทีละตัว
//
// backend คิดแบบเดียวกัน: ส่ง units มาไม่ว่าง จำนวนที่บันทึกจริงจะเท่ากับ len(units) เสมอ ไม่สนค่า qty ที่ส่งมา
// ส่ง units ว่างถึงค่อยใช้ qty ฟอร์มนี้เลยทำช่องจำนวนให้ตรงกับที่ backend จะบันทึกจริงเสมอ (อ่านอย่างเดียวเมื่อมีรายการเครื่อง)
// กันคนเข้าใจผิดว่าเลขที่พิมพ์ในช่องจำนวนจะถูกใช้ทั้งที่มีรายการเครื่องกรอกอยู่
//
// บันทึกแล้ว backend ตัดยอดคงเหลือของใบนั้นให้ในธุรกรรมเดียวกับการบันทึกประวัติ
// ---------------------------------------------------------------------------

// แถวเปล่าเริ่มต้นของรายการหมายเลขเครื่อง
const blankDeductUnit = () => ({
  key: Math.random().toString(36).slice(2),
  machineNo: ''
});

function DeductStockModal({
  branch,
  onClose,
  onSaved
}) {
  const r = branch.row;
  const remain = r.HasRemain ? r.Remain || 0 : 0;

  const [invoiceNo, setInvoiceNo] = useState('');
  const [invoiceDate, setInvoiceDate] = useState(todayYMD());
  const [manualQty, setManualQty] = useState('1');

  const [remark, setRemark] = useState('');
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');

  // หมายเลขเครื่อง IT Controller ที่จ่ายออกไปกับ Invoice ใบนี้ — พิมพ์เอง ไม่บังคับ
  // เว้นว่างทุกแถวก็บันทึกได้ โดยใช้ตัวเลขจากช่องจำนวนด้านบนแทน
  const [units, setUnits] = useState([blankDeductUnit()]);
  // กล่องวางยกชุดกางอยู่ในฟอร์ม ไม่ใช่ popup — แบบเดียวกับฟอร์มเพิ่มใบอนุญาตนำเข้า
  const [pasteOpen, setPasteOpen] = useState(false);

  function updateUnit(key, value) {
    setUnits(list => list.map(u => u.key === key ? {
      ...u,
      machineNo: value
    } : u));
  }

  function removeUnit(key) {
    setUnits(list => list.length <= 1 ? [blankDeductUnit()] : list.filter(u => u.key !== key));
  }

  // วางหมายเลขเครื่องทีเดียวหลายตัว — ไม่ต้องกดเพิ่มแถวแล้วพิมพ์ทีละอัน
  //
  // เลขที่วางมาเติม "ต่อท้าย" ของที่กรอกไว้แล้ว ไม่ล้างทิ้ง เพราะคนมักพิมพ์ไปแล้วบางส่วน
  // แถวเปล่าที่ค้างอยู่ถูกใช้เป็นที่ลงเลขตัวแรก ๆ ก่อน แล้วค่อยต่อแถวใหม่
  // เลขที่มีอยู่ในรายการแล้วข้ามไป (คัดลอกจากไฟล์มักติดแถวซ้ำมาด้วย)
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
      for (; at < fresh.length; at++) out.push({ ...blankDeductUnit(), machineNo: fresh[at] });
      return out;
    });
  }

  // ปุ่ม +/- ของช่องจำนวน — กดแล้วขยับทีละ 1 ต่ำสุดที่ 0 ไม่ให้ติดลบ
  function stepQty(delta) {
    setManualQty(q => String(Math.max(0, (Number(q) || 0) + delta)));
  }

  // แถวที่พิมพ์หมายเลขเครื่องไว้จริง — แถวเปล่าไม่นับ จะได้กดเพิ่มแถวเผื่อไว้ได้
  const filledUnits = useMemo(() => units.map(u => u.machineNo.trim()).filter(Boolean), [units]);

  // หมายเลขซ้ำกันเองในรายการ — บอกตั้งแต่ตอนพิมพ์ ไม่ใช่ให้ backend ปัดกลับมาทีหลัง
  const dupKeys = useMemo(() => {
    const count = new Map();
    for (const no of filledUnits) {
      const k = codeKey(no);
      if (k) count.set(k, (count.get(k) || 0) + 1);
    }
    return new Set([...count.entries()].filter(([, n]) => n > 1).map(([k]) => k));
  }, [filledUnits]);

  // จำนวน: พิมพ์หมายเลขเครื่องไว้ก็เดินตามจำนวนนั้นเสมอ (ตรงกับที่ backend จะบันทึกจริง)
  // ไม่พิมพ์เลยถึงใช้ตัวเลขที่พิมพ์เองในช่องจำนวน
  const qtyNum = filledUnits.length > 0 ? filledUnits.length : Number(manualQty) || 0;
  const overRemain = qtyNum > remain;

  const submit = async e => {
    e.preventDefault();
    setError('');
    if (!invoiceNo.trim()) return setError('กรุณากรอกเลขที่ Invoice');
    if (!invoiceDate) return setError('กรุณาเลือกวันที่ Invoice');
    if (dupKeys.size > 0) return setError(`หมายเลขเครื่องซ้ำกันเองในรายการ: ${[...dupKeys].join(', ')}`);
    if (qtyNum <= 0) return setError('กรุณาระบุจำนวนที่จะตัด หรือกรอกหมายเลขเครื่อง IT Controller');
    if (overRemain) return setError(`ตัดสต็อค ${qtyNum} เครื่อง แต่ใบนี้เหลืออยู่ ${remain} เครื่อง`);
    setSaving(true);
    try {
      await createITControllerDeduction({
        renewalId: r.ID,
        invoiceNo: invoiceNo.trim(),
        invoiceDate,
        units: filledUnits,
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

  return <ModalShell title="ตัดสต็อก IT Controller" subtitle="Deduct Stock by Invoice" icon={<CubeIcon className="size-7" />} onClose={onClose} wide>
      <form className="elp-form sic-form" onSubmit={submit}>
        {/* ใบที่กำลังตัดอยู่ แสดงให้ดูเฉย ๆ เพราะมาจากแถวที่กดปุ่ม */}
        <div className="sic-deduct-on">
          <span className="sic-deduct-on-item">
            <span className="sic-deduct-on-label">ใบอนุญาตนำออก</span>
            <span className="sic-deduct-on-value">{r.ExportLicenseNo || DASH}</span>
          </span>
          <span className="sic-deduct-on-item">
            <span className="sic-deduct-on-label">ใบอนุญาตนำเข้า</span>
            <span className="sic-deduct-on-value">{r.ImportLicenseNo || DASH}</span>
          </span>
          <span className="sic-deduct-on-item">
            <span className="sic-deduct-on-label">ประเทศ</span>
            <span className="sic-deduct-on-value"><CountryTag country={r.Country} dash={DASH} /></span>
          </span>
          <span className="sic-deduct-on-item sic-deduct-on-num">
            <span className="sic-deduct-on-label">คงเหลือ</span>
            <span className="sic-deduct-on-value">{remain} เครื่อง</span>
          </span>
        </div>

        {/* เลขที่ Invoice เป็นเลขใหม่ของรอบที่จ่ายออก ไม่ใช่เลขอินวอยซ์นำเข้าที่ติดมากับใบ
            จึงเป็นช่องพิมพ์เปล่า ไม่เติมให้ และไม่เอาไปค้นอะไร */}
        <FormSection th="ข้อมูลการใช้งาน (Invoice)" en="Invoice Information" icon={<DocumentTextIcon className="size-5" />}>
          <div className="sic-inv-row">
            <div className="elp-field">
              <label className="elp-label" htmlFor="elp-deduct-inv">
                เลขที่ Invoice <span className="elp-req">*</span>
              </label>
              <input id="elp-deduct-inv" type="text" className="elp-input" value={invoiceNo} onChange={e => setInvoiceNo(e.target.value)} maxLength={60} autoFocus placeholder="พิมพ์เลขที่ Invoice" />
            </div>
            <div className="elp-field">
              <label className="elp-label">
                วันที่ Invoice <span className="elp-req">*</span>
              </label>
              <DatePickerField value={invoiceDate} onChange={setInvoiceDate} placeholder="เลือกวันที่" />
            </div>
            <div className="elp-field">
              <label className="elp-label" htmlFor="elp-deduct-qty">
                จำนวน <span className="elp-req">*</span>
              </label>
              {/* มีหมายเลขเครื่องกรอกไว้ด้านล่างก็อ่านอย่างเดียว เดินตามจำนวนแถวที่กรอกเสมอ
                  ให้พิมพ์ทับได้เมื่อไหร่ จำนวนกับรายการเครื่องจะหลุดจากกันทันที
                  ยังไม่ได้กรอกหมายเลขเครื่องเลยถึงพิมพ์เอง/ใช้ปุ่ม +/- ในช่องนี้ได้ */}
              <div className={'sic-qtybox' + (filledUnits.length > 0 ? ' is-readonly' : ' has-stepper') + (overRemain ? ' is-over' : '')}>
                {filledUnits.length === 0 && <button type="button" className="sic-qtybox-step" onClick={() => stepQty(-1)} disabled={(Number(manualQty) || 0) <= 0} aria-label="ลดจำนวน">
                    <MinusIcon className="size-3.5" />
                  </button>}
                <input id="elp-deduct-qty" type="text" inputMode="numeric" className="sic-qtybox-input" value={filledUnits.length > 0 ? qtyNum : manualQty} onChange={e => setManualQty(e.target.value.replace(/[^0-9]/g, ''))} readOnly={filledUnits.length > 0} tabIndex={filledUnits.length > 0 ? -1 : 0} placeholder="0" aria-describedby="elp-deduct-units" />
                {filledUnits.length === 0 && <button type="button" className="sic-qtybox-step" onClick={() => stepQty(1)} aria-label="เพิ่มจำนวน">
                    <PlusIcon className="size-3.5" />
                  </button>}
                <span className="sic-qtybox-unit">เครื่อง</span>
              </div>
            </div>
          </div>

          {overRemain && <div className="sic-inv-note">
              <span className="sic-inv-bad">ตัดสต็อค {qtyNum} เครื่อง แต่ใบนี้เหลืออยู่ {remain} เครื่อง</span>
            </div>}
        </FormSection>

        {/* พิมพ์หมายเลขเครื่องเอง ไม่บังคับ — เว้นว่างทุกแถวก็บันทึกได้ โดยใช้ตัวเลขจากช่องจำนวนด้านบนแทน */}
        <FormSection th="รายการเครื่อง" en="IT Controller Serial Numbers (optional)" icon={<CubeIcon className="size-5" />}>
          <div className="sic-munits">
            <div className="sic-munit-head" id="elp-deduct-units">
              <span>#</span>
              <span>หมายเลขเครื่อง <span className="elp-req">*</span></span>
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
              <button type="button" className="ail-btn-ghost" onClick={() => setUnits(l => [...l, blankDeductUnit()])}>
                <PlusIcon className="size-4" /> เพิ่มแถว
              </button>
              {/* วางทั้งก้อนจาก Excel ได้ ไม่ต้องไล่เพิ่มแถวแล้วพิมพ์ทีละเครื่อง */}
              <button type="button" className="ail-btn-ghost" onClick={() => setPasteOpen(v => !v)}>
                <ClipboardDocumentListIcon className="size-4" /> วางข้อความ
              </button>
              {filledUnits.length > 0 && <button type="button" className="ail-btn-ghost sic-munit-clear" onClick={() => setUnits([blankDeductUnit()])}>
                  <TrashIcon className="size-4" /> ล้างรายการ
                </button>}
              <span className="sic-munit-total">กรอกแล้ว {filledUnits.length} เครื่อง</span>
            </div>

            <PasteSerialsBox open={pasteOpen} id="elp-deduct-paste" onCancel={() => setPasteOpen(false)} onApply={pasteUnits} />
          </div>
        </FormSection>

        {/* หมายเหตุเป็นช่องเดียว ไม่ต้องมีหัวข้อของตัวเอง
            แยกเป็นอีกกล่องทำให้ฟอร์มยาวขึ้นหนึ่งช่วง ทั้งที่เป็นช่องเดียว */}
        <div className="elp-field sic-remark sic-remark-loose">
          <label className="elp-label" htmlFor="elp-deduct-remark">หมายเหตุ</label>
          <textarea id="elp-deduct-remark" className="elp-input elp-textarea" value={remark} onChange={e => setRemark(e.target.value)} rows={2} maxLength={500} />
        </div>

        {error && <p className="form-error elp-form-error" role="alert">{error}</p>}

        <div className="elp-modal-actions">
          <button type="button" className="elp-btn-cancel" onClick={onClose} disabled={saving}>
            <XMarkIcon className="size-5" /> ยกเลิก
          </button>
          <button type="submit" className="elp-btn-save" disabled={saving || qtyNum <= 0 || overRemain || !invoiceNo.trim()}>
            <CubeIcon className="size-5" /> {saving ? 'กำลังบันทึก...' : 'บันทึกการตัดสต็อก'}
          </button>
        </div>
      </form>
    </ModalShell>;
}


// ---------------------------------------------------------------------------
// อนุมัติปิดใบอนุญาตนำออก
//
// ใบที่ยอดคงเหลือลงถึง 0 เองระบบขึ้นว่า "นำออกแล้ว" ให้อยู่แล้ว
// ส่วนใบที่ของยังค้างแต่หน้างานรู้ว่าจบแล้ว ต้องมีคนกดยืนยันพร้อมเหตุผล
// ระบบไม่ปิดให้เอง เพราะ "หมดอายุ" กับ "งานจบ" คนละเรื่องกัน
//
// การกดปิดไม่ไปแตะยอดคงเหลือหรือข้อมูลเครื่องรายตัว บันทึกแยกไว้ ยกเลิกได้
// ---------------------------------------------------------------------------

function CloseExportLicenseModal({
  branch,
  onClose,
  onSaved
}) {
  const r = branch.row;
  const remain = r.HasRemain ? r.Remain || 0 : 0;
  const [note, setNote] = useState('');
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');

  const submit = async e => {
    e.preventDefault();
    setError('');
    if (!note.trim()) return setError('กรุณากรอกหมายเหตุว่าปิดใบนี้เพราะอะไร');
    setSaving(true);
    try {
      await closeLicenseManually({
        type: 'EXPORT',
        licenseNo: String(r.ExportLicenseNo || '').trim(),
        note: note.trim(),
        remainAtClose: remain
      });
      toastSuccess('ปิดใบแล้ว สถานะเปลี่ยนเป็นนำออกแล้ว');
      onSaved();
    } catch (err) {
      setError(err?.message || 'ปิดใบไม่สำเร็จ');
    } finally {
      setSaving(false);
    }
  };

  return <ModalShell title="อนุมัติปิดใบอนุญาตนำออก" subtitle="Close Export License" icon={<CheckCircleIcon className="size-7" />} onClose={onClose} wide>
      <form className="elp-form sic-form" onSubmit={submit}>
        <div className="sic-deduct-on">
          <span className="sic-deduct-on-item">
            <span className="sic-deduct-on-label">ใบอนุญาตนำออก</span>
            <span className="sic-deduct-on-value">{r.ExportLicenseNo || DASH}</span>
          </span>
          <span className="sic-deduct-on-item">
            <span className="sic-deduct-on-label">ใบอนุญาตนำเข้า</span>
            <span className="sic-deduct-on-value">{r.ImportLicenseNo || DASH}</span>
          </span>
          <span className="sic-deduct-on-item">
            <span className="sic-deduct-on-label">ประเทศ</span>
            <span className="sic-deduct-on-value"><CountryTag country={r.Country} dash={DASH} /></span>
          </span>
          <span className="sic-deduct-on-item sic-deduct-on-num">
            <span className="sic-deduct-on-label">คงเหลือ</span>
            <span className="sic-deduct-on-value">{r.HasRemain ? `${remain} เครื่อง` : DASH}</span>
          </span>
        </div>

        <FormSection th="หมายเหตุ" en="Reason for closing" icon={<DocumentTextIcon className="size-5" />}>
          {/* เก็บเหตุผลไว้เสมอ เพราะการปิดใบเป็นการตัดสินใจของคน ไม่ใช่ของระบบ
              ต้องตอบย้อนหลังได้ว่าใครปิดและปิดเพราะอะไร */}
          <div className="elp-field">
            <textarea id="elp-close-note" className="elp-input elp-textarea" value={note} onChange={e => setNote(e.target.value)} rows={2} maxLength={255} autoFocus />
          </div>
        </FormSection>

        {error && <p className="form-error elp-form-error" role="alert">{error}</p>}

        <div className="elp-modal-actions">
          <button type="button" className="elp-btn-cancel" onClick={onClose} disabled={saving}>
            <XMarkIcon className="size-5" /> ยกเลิก
          </button>
          <button type="submit" className="elp-btn-save" disabled={saving || !note.trim()}>
            <CheckCircleIcon className="size-5" /> {saving ? 'กำลังบันทึก...' : 'อนุมัติปิดใบ'}
          </button>
        </div>
      </form>
    </ModalShell>;
}

export function ModalShell({
  title,
  subtitle,
  icon,
  onClose,
  wide = false,
  children
}) {
  const ref = useRef(null);
  useEffect(() => {
    const onKey = e => {
      if (e.key === 'Escape') onClose();
    };
    document.addEventListener('keydown', onKey);
    return () => document.removeEventListener('keydown', onKey);
  }, [onClose]);
  return <div className="elp-overlay" role="dialog" aria-modal="true" aria-label={title}>
      <button type="button" className="elp-overlay-backdrop" aria-label="ปิด" onClick={onClose} />
      <div className={`elp-modal ${wide ? 'elp-modal-wide' : ''}`} ref={ref}>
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

function FormRow({
  n,
  icon,
  label,
  hint,
  required,
  aside,
  below,
  error,
  children
}) {
  return <div className={'elp-row' + (error ? ' elp-row-invalid' : '')}>
      <div className="elp-row-label">
        <span className="elp-row-icon">{icon}</span>
        <span className="elp-row-title">
          {n}. {label} {required && <span className="elp-req">*</span>}
        </span>
      </div>
      <div className="elp-row-control">
        {/* aside = ยืนข้างช่อง (ช่องต้องหดให้ที่) · below = อยู่ใต้ช่อง (ช่องเต็มความกว้าง)
            ทุกช่องในฟอร์มอยู่คอลัมน์เดียวกัน ขอบขวาจึงต้องจบที่แนวเดียวกัน
            อะไรที่ไม่ใช่ตัวช่องกรอกเอง ให้ลงไปอยู่ข้างล่าง อย่าไปเบียดความกว้างของช่อง */}
        <div className="elp-row-control-main">
          {children}
          {aside}
        </div>
        {below}
        {/* ข้อความเตือนอยู่ใต้ช่องของตัวเอง ไม่ได้ไปรวมไว้ท้ายฟอร์ม
            กรอกช่องนั้นครบเมื่อไหร่ข้อความจะหายไปเอง */}
        {error && <span className="elp-row-error" role="alert">
            <ExclamationTriangleIcon className="size-4" />
            {error}
          </span>}
        {hint && !error && <span className="elp-row-hint">{hint}</span>}
      </div>
    </div>;
}
