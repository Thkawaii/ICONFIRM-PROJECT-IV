import { useCallback, useEffect, useMemo, useState } from 'react';
import AppShell from '../components/AppShell.jsx';
import FileDropZone from '../components/Filedropzone.jsx';
import AddImportLicenseModal from '../components/AddImportLicenseModal.jsx';
import SelectField from '../components/Selectfield.jsx';
import { PreviewResult, ChangePreview } from '../components/FormatTools.jsx';
import ExportLicensePanel, { ModalShell, ReadRow, StatusBadge } from '../components/ExportLicensePanel.jsx';
import CountryTag, { CountryFlag } from '../components/CountryFlag.jsx';
import { WH_NAV_ITEMS } from './Importlicensepage.jsx';
import { uploadImportLicense, previewImportLicense } from '../api/importLicense.js';
import { getImportLicenseOptions } from '../api/licenseRenewal.js';
import { getLicenseOverview, getLicenseDetail, deleteLicenseOverviewEntry, uploadLicenseRenewalHistory, previewLicenseRenewalHistory, licenseDaysLabel, licenseDaysHint, LICENSE_STATUS_CLASS, LICENSE_TYPE_LABEL, COUNTRY_ALL, COUNTRY_NONE, COUNTRY_MULTI, COUNTRY_MULTI_LABEL, isMultiCountry, countryKey, countryKeys, countryLabel, countryDisplay, clearLicenseOverview, setLicenseIssueDate, closeLicenseManually, reopenLicenseManually, lookupTrace, getLicenseSerials, CLEAR_SCOPE, TYPE_FILTER_ALL, STATUS_FILTER_ALL, TYPE_FILTER_OPTIONS, STATUS_FILTER_OPTIONS, matchTypeFilter, matchStatusFilter, matchCountryFilter } from '../api/licenseOverview.js';
import { formatThaiDate } from '../lib/licenseExpiry.js';
import DatePickerField from '../components/DatePickerField.jsx';
import { confirmDelete, toastError, toastSuccess } from '../lib/toast.js';
import { ArrowPathIcon, CheckCircleIcon, CubeIcon, EyeIcon, FunnelIcon, GlobeAltIcon, PlusIcon, MagnifyingGlassIcon, ChevronDoubleLeftIcon, ChevronDoubleRightIcon, ChevronLeftIcon, ChevronRightIcon, ArrowDownTrayIcon, ClockIcon, CloudArrowUpIcon, DocumentTextIcon, ReceiptPercentIcon, ShieldCheckIcon, TrashIcon, XCircleIcon, XMarkIcon } from '../components/icons.jsx';

// ---------------------------------------------------------------------------
// License Overview
//
// 1. Upload — แยก 3 แท็บตามไฟล์ที่ผู้ใช้ทำงานจริง (Import / Export / Renewal)
//    ไม่บังคับรวมไฟล์ และใช้ API เดิมของ Import / Export ทุกอย่าง
// 2. Overview — ดู Import + Export ในตารางเดียว กรองได้ตามประเภทและสถานะ
// 3. Detail — กดดูใบไหนก็เห็นประวัติการต่ออายุทั้งโซ่ (เลขใบเก่า → เลขใบใหม่)
// ---------------------------------------------------------------------------

const DASH = '—';

// issueDateRank: วันที่ออกใบอนุญาตในรูปตัวเลข ใช้เรียงลำดับ
//
// คืน null เมื่อยังไม่ได้ระบุวันที่ หรือค่าที่อ่านเป็นวันที่ไม่ได้
// (backend ส่งวันที่เป็น null ได้ เพราะเก็บเป็น *time.Time)
function issueDateRank(v) {
  if (!v) return null;
  const t = new Date(v).getTime();
  return Number.isNaN(t) ? null : t;
}

// คอลัมน์ NO. ในชีตต่ออายุเขียนว่า "Completed 01" สำหรับกลุ่มที่ปิดงานแล้ว
// สถานะปิดงานมีป้ายบอกอยู่แล้ว ในช่องลำดับจึงเหลือแค่ตัวเลขพอ
function groupNoLabel(v) {
  const s = String(v || '').trim();
  if (!s) return '';
  const m = s.match(/^completed\s*(.*)$/i);
  return m ? m[1].trim() || s : s;
}


// แต่ละแท็บผูกกับ API ของไฟล์ประเภทนั้น — ของเดิมไม่ถูกแตะ
//
// ไม่มีตัวเลือก Export License แล้ว ไฟล์ Serial Allocation ไม่ได้ถูกใช้ในหน้านี้
// เลขเครื่องที่ไปเชื่อมกับ WH / MFG สร้างจาก Planning · Engine · WH · MasterData
// ไฟล์นั้นเป็นแค่คอลัมน์อ้างอิงเสริม ไม่ใช่ต้นทางของเลขเครื่อง
// ถ้าวันหนึ่งต้องอัปจริง ยังทำได้ที่หน้าใบอนุญาตนำออก
const UPLOAD_TABS = [{
  key: 'import',
  label: 'License (Import / Export)',
  icon: <DocumentTextIcon className="size-4" />,
  dropLabel: 'อัปโหลดบัญชีใบอนุญาตนำเข้า (Import.xlsx)',
  preview: previewImportLicense,
  upload: uploadImportLicense
}, {
  key: 'renewal',
  label: 'Renewal License',
  icon: <ArrowPathIcon className="size-4" />,
  dropLabel: 'อัปโหลดไฟล์ต่ออายุ (Renewal.xlsx)',
  preview: previewLicenseRenewalHistory,
  upload: uploadLicenseRenewalHistory
}];
// ป้ายสถานะ — บอกจำนวนวันในป้ายเลย
// ใกล้หมดอายุ N วัน / เลยกำหนด N วัน / ปกติ N วัน
function statusBadge(status, daysLeft) {
  const label = licenseDaysLabel(status, daysLeft);
  return <span className={LICENSE_STATUS_CLASS[status] || 'il-badge il-badge-muted'}>
      {label}
    </span>;
}

// ---------------------------------------------------------------------------
// ส่วนอัปโหลด — เลือกประเภทไฟล์จาก dropdown เดียว แล้วอัปโหลดได้เลย
//
// ไฟล์ทั้งสองประเภทยังยิงเข้า API เดิมของแต่ละฝั่งเหมือนเดิมทุกอย่าง
// เปลี่ยนแค่วิธีเลือกให้เหลือขั้นตอนเดียว: เลือกประเภท → วางไฟล์ → อัปโหลด
// ---------------------------------------------------------------------------
function UploadPanel({
  onUploaded,
  onManualAdd
}) {
  const [kindKey] = useState('import');
  const [file, setFile] = useState(null);
  const [busy, setBusy] = useState(false);
  const [result, setResult] = useState(null);
  const active = UPLOAD_TABS.find(t => t.key === kindKey) || UPLOAD_TABS[0];
  async function run(kind) {
    if (!file || busy) return;
    setBusy(true);
    setResult(null);
    try {
      const data = kind === 'preview' ? await active.preview(file) : await active.upload(file);
      setResult({
        kind,
        data
      });
      if (kind === 'upload') {
        toastSuccess(data?.message || 'อัปโหลดสำเร็จ');
        setFile(null);
        await onUploaded?.();
      }
    } catch (err) {
      setResult({
        kind,
        error: err.message || 'ไม่สำเร็จ'
      });
      if (kind === 'upload') toastError(err.message || 'อัปโหลดไม่สำเร็จ');
    } finally {
      setBusy(false);
    }
  }
  const skippedCount = Number(result?.data?.skipped) || 0;
  return <div className="wh-upload-card lo-upload-card">
      <div className="lo-upload-pick">
        <span className="lo-upload-pick-label">
          <CloudArrowUpIcon className="size-4" /> Upload License
        </span>
      </div>

      <div className="fdz-row">
        <FileDropZone file={file} onSelect={f => {
        setFile(f);
        setResult(null);
      }} accept=".xlsx,.xls,.csv" label={active.dropLabel} disabled={busy} />
        <button className="wh-modal-cancel" onClick={() => run('preview')} disabled={busy || !file}>
          {busy ? 'กำลังทำงาน...' : 'ตรวจสอบก่อนอัปโหลด'}
        </button>
        <button className="wh-issue-btn" onClick={() => run('upload')} disabled={busy || !file}>
          {busy ? 'กำลังอัปโหลด...' : 'อัปโหลด'}
        </button>

        {/* อีกทางที่ข้อมูลเข้าระบบได้ นอกจากอัปไฟล์
            ล็อตเล็ก ๆ ไม่กี่เครื่องไม่คุ้มกับการเปิด Excel ทำไฟล์ให้หัวคอลัมน์ตรง
            อยู่ท้ายแถวเดียวกับปุ่มอัปโหลด เป็นทางเลือกคู่กัน ไม่ใช่ปุ่มรองที่ซ่อนอยู่ข้างล่าง */}
        {onManualAdd && <button type="button" className="wh-issue-btn il-manual-btn" onClick={onManualAdd} disabled={busy}>
            <PlusIcon className="size-4" /> เพิ่มใบอนุญาตนำเข้า
          </button>}
      </div>

      {result?.error && <p className="upload-card-msg upload-card-msg-err wh-upload-msg">{result.error}</p>}

      {/* สรุปผลบรรทัดเดียว — ไม่ไล่รายการปัญหาทีละแถว
          ไฟล์จริงมีแถวที่ข้ามได้เป็นพันแถว (เช่น เครื่องที่ไม่มี IT Controller)
          ถ้าขึ้นทุกบรรทัดจะยาวจนกลบข้อความที่สำคัญจริง ๆ */}
      {result?.data && !result.error && result.data.headerFound !== false && <p className="upload-card-msg upload-card-msg-ok wh-upload-msg">
          {result.data.message || (result.kind === 'preview' ? 'ตรวจไฟล์แล้ว' : 'อัปโหลดสำเร็จ')}
          {/* หน้า Renewal ข้อความจาก backend บอกจำนวน "ข้าม" ไว้ในตัวเองอยู่แล้ว (เช่น
              "ประวัติการต่ออายุใหม่: ไม่มีในไฟล์นี้") ถ้าโชว์ซ้ำอีกบรรทัดจะงงว่าทำไมบอก 2 รอบ */}
          {skippedCount > 0 && kindKey !== 'renewal' && <span className="lo-upload-skip"> ข้าม {skippedCount} แถวที่ใช้ไม่ได้</span>}
        </p>}

      {/* ตรวจสอบก่อนอัปโหลด — กางให้เห็นว่าแถวไหนจะถูกเพิ่ม อัปเดต หรือลบ
          ใช้ตัวเดียวกับหน้าใบอนุญาตนำเข้า/นำออก จะได้อ่านแบบเดียวกันทั้งระบบ */}
      {result?.kind === 'preview' && result?.data && !result.error && (result.data.summary ? <ChangePreview result={result.data} /> : <PreviewResult result={result.data} />)}
    </div>;
}

// ---------------------------------------------------------------------------
// Renewal History — เลขใบเก่า → เลขใบใหม่ ทุกครั้งที่ต่ออายุ
// ---------------------------------------------------------------------------
// กล่องยืนยันอนุมัติปิดใบนำออก
//
// แยกเป็นกล่องของตัวเองแทนที่จะฝังไว้ในหน้ารายละเอียด เพราะการปิดใบเป็นการ
// ตัดสินใจที่ย้อนกลับได้ยากในสายตาผู้ใช้ — ต้องมีจังหวะให้หยุดคิดก่อนกดจริง
//
// ช่องเหตุผลไม่บังคับ ใส่หรือไม่ใส่ก็ปิดได้ แต่ถ้าใส่ไว้จะช่วยคนที่มาอ่านย้อนหลัง
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// การ์ดผลการสืบ S/N
//
// ช่องค้นหาของหน้านี้หาได้แต่เลขใบอนุญาต พอพิมพ์หมายเลขเครื่องลงไปจึงขึ้นว่า
// "ไม่พบรายการ" ทั้งที่เครื่องนั้นมีอยู่ในระบบ — แค่คนละระดับข้อมูล
// ใบอนุญาตหนึ่งใบคุมเครื่องเป็นร้อย ตารางจึงไม่มีแถวของเครื่องรายตัว
//
// การ์ดนี้ตอบคำถามที่คนถามจริง ๆ เวลาพิมพ์ S/N ลงไป: เครื่องนี้ใช้ใบไหนอยู่
// ออกวันไหน เหลืออีกกี่วัน
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// ผลการตรวจสอบข้อมูล — บรรทัดเดียว
//
// ซ้ายสุดบอกว่าเลขที่พิมพ์ลงไปคือเลขอะไร ตามด้วยช่องข้อมูลเรียงในแถวเดียวกัน
// ช่องที่แสดงขึ้นกับว่าพิมพ์อะไรมา เพราะแต่ละเลขตอบคนละคำถาม
// ---------------------------------------------------------------------------

function LookupLine({
  kindLabel,
  code,
  fields
}) {
  return <div className="lo-line">
      <div className="lo-line-head">
        <span className="lo-line-kind">{kindLabel}</span>
        <span className="lo-line-code">{code || DASH}</span>
      </div>

      <dl className="lo-line-fields">
        {fields.map(([k, v]) => <div className="lo-line-field" key={k}>
            <dt>{k}</dt>
            {/* ช่องที่ยังไม่มีค่าใส่ขีดจาง ๆ ไม่ให้เด่นเท่าค่าจริงที่อยู่ข้าง ๆ */}
            <dd className={v ? undefined : 'lo-line-none'}>{v || DASH}</dd>
          </div>)}
      </dl>
    </div>;
}

function SerialTraceCard({
  trace,
  notFound,
  serial,
  viaMachine = '',
  viaProduction = ''
}) {
  if (notFound) {
    return <div className="lo-line lo-line-empty">
        ไม่พบ <strong>{serial}</strong> ในระบบ
        <span className="lo-line-hint">ตรวจว่าอัปโหลดบัญชีแสดงหมายเลขเครื่องของล็อตนี้แล้วหรือยัง</span>
      </div>;
  }
  if (!trace) return null;

  // ประเทศที่แสดง: แผนผลิตล่าสุดชนะทะเบียนใบอนุญาตนำเข้า
  //
  // เครื่องเปลี่ยนประเทศระหว่างทางได้ (spec change) — แผน PCP รอบแรกลง Indonesia
  // รอบหลังแก้เป็น Malaysia แล้วอัปไฟล์ทับ ส่วนคอลัมน์ "ส่งออกไปประเทศ" ในทะเบียน
  // ใบนำเข้าไม่ขยับตาม เพราะเป็นภาพ ณ วันที่ยื่นเอกสาร
  //
  // ค้นจากหมายเลขเครื่องแล้วได้ประเทศเดิมจึงเป็นคำตอบที่ล้าสมัย ไม่ใช่คำตอบที่ผิดรูป
  // backend ส่ง planCountry มาเมื่อหาแผนของเครื่องที่กล่องนี้ถูกจ่ายให้เจอ
  const countryValue = trace.planCountry || trace.exportCountry;
  const country = countryDisplay(countryValue) || countryValue;

  // พิมพ์เลขเครื่อง (Machine No.) มา ตอบว่าเครื่องคันนั้นใช้กล่องไหน
  // พิมพ์ S/N ของกล่องมา ตอบว่ากล่องนั้นอยู่ใต้ใบไหนและไปอยู่กับเครื่องคันไหน
  // ค้นด้วยเลขไหน เลขนั้นขึ้นหัวการ์ด ที่เหลือเป็นของที่ระบบหามาให้
  // ไม่งั้นพิมพ์เลขหนึ่งลงไปแล้วได้การ์ดที่พาดหัวด้วยอีกเลขหนึ่ง จะงงว่าของใคร
  const fields = viaProduction ? [['หมายเลขเครื่อง (S/N)', trace.serialNo], ['P/N', trace.partNo], ['Machine No.', trace.machineNo], ['ประเทศ', country]] : viaMachine ? [['หมายเลขเครื่อง (S/N)', trace.serialNo], ['P/N', trace.partNo], ['หมายเลขการผลิต', trace.productionNo], ['ประเทศ', country]] : [['P/N', trace.partNo], ['หมายเลขการผลิต', trace.productionNo], ['Import License', trace.importLicenseNo], ['Export License', trace.exportLicenseNo], ['Machine No.', trace.machineNo], ['ประเทศ', country]];

  const kindLabel = viaProduction ? 'หมายเลขการผลิต (IMEI)' : viaMachine ? 'Machine No.' : 'หมายเลขเครื่อง (S/N)';

  // เปลี่ยนค่าที่แสดงเงียบ ๆ ไม่ได้ ไม่งั้นคนที่เปิดไฟล์ทะเบียนเทียบอยู่จะงงว่าทำไมไม่ตรง
  // บอกตรง ๆ ว่าเลขนี้มาจากแผนล่าสุด และทะเบียนยังเขียนอะไรไว้
  return <>
      <LookupLine kindLabel={kindLabel} code={viaProduction || viaMachine || trace.serialNo} fields={fields} />
      {trace.countryChanged && <p className="lo-line-note">{trace.countryChanged}</p>}
    </>;
}

// ---------------------------------------------------------------------------
// ผลการค้นด้วยเลขใบอนุญาต
//
// พิมพ์เลขใบนำเข้า → ตอบว่าใบนี้ออกไปด้วยใบนำออกเลขไหน พร้อมวันของใบนำเข้าเอง
// พิมพ์เลขใบนำออก → ตอบว่าใบนี้มาจากใบนำเข้าใบไหน พร้อมวันของใบนำออกเอง
//
// เลขใบนำออกที่ตอบเป็น "ใบล่าสุดที่ต่ออายุ" เสมอ แม้จะพิมพ์เลขรอบเก่าเข้ามา
// ---------------------------------------------------------------------------

function LicenseTraceCard({
  license,
  query
}) {
  if (!license) return null;

  const isExportQuery = license.queryKind === 'export';
  const branches = license.branches || [];

  // ใบนำเข้าใบเดียวแตกได้หลายประเทศ คนละเลขใบนำออก
  // เขียนติดกันเฉย ๆ คนจะหยิบเลขของอีกประเทศไปใช้ จึงติดชื่อประเทศไว้กับเลขทุกตัว
  const exportCell = !isExportQuery && branches.length > 1 ? <span className="lo-line-multi">
        {branches.map(b => <span className="lo-line-multi-item" key={b.exportLicenseNo || b.country}>
            {b.exportLicenseNo || DASH}
            <i>{countryDisplay(b.country) || b.country}</i>
          </span>)}
      </span> : license.exportLicenseNo;

  const country = countryDisplay(license.country) || license.country;
  const qty = license.machines > 0 ? `${license.machines} เครื่อง` : license.stock > 0 ? `${license.stock} เครื่อง` : DASH;

  const fields = isExportQuery ? [['Import License', license.importLicenseNo], ['วันที่ออกใบอนุญาต', formatThaiDate(license.exportIssueDate)], ['วันหมดอายุ', formatThaiDate(license.exportExpireAt)], ['จำนวน', qty], ['ประเทศ', country]] : [['Export License', exportCell], ['วันที่ออกใบอนุญาต', formatThaiDate(license.importIssueDate)], ['วันหมดอายุ', formatThaiDate(license.importExpireAt)], ['เลขอินวอยซ์นำเข้า', license.invoiceNo], ['จำนวน', qty], ['ประเทศ', country]];

  return <LookupLine kindLabel={isExportQuery ? 'Export License' : 'Import License'} code={isExportQuery ? query || license.exportLicenseNo : license.importLicenseNo} fields={fields} />;
}

function LicenseDetailModal({
  target,
  onClose,
  onChanged
}) {
  const [data, setData] = useState(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const [issueDate, setIssueDate] = useState('');
  const [savingDate, setSavingDate] = useState(false);
  const [serials, setSerials] = useState([]);
  const [serialCounts, setSerialCounts] = useState({
    total: 0,
    issued: 0,
    pending: 0
  });
  const [serialsLoading, setSerialsLoading] = useState(false);
  const [serialQ, setSerialQ] = useState('');

  // เรียงเครื่องที่ยังไม่จ่ายขึ้นก่อนเสมอ เพราะนั่นคือสิ่งที่ต้องตามต่อ
  // เครื่องที่จ่ายแล้วเป็นแค่หลักฐานย้อนหลัง ไม่ต้องรีบเห็น
  const shownSerials = useMemo(() => {
    const term = serialQ.trim().toLowerCase();
    const list = term ? serials.filter(sr => [sr.serialNo, sr.machineNo, sr.productionNo].some(v => String(v || '').toLowerCase().includes(term))) : serials;
    return [...list].sort((a, b) => Number(a.issued) - Number(b.issued));
  }, [serials, serialQ]);

  // โหลดรายชื่อเครื่องแยกจากรายละเอียดใบ เพื่อให้กล่องเปิดขึ้นมาแสดงผลได้ทันที
  // ไม่ต้องรอ query ที่หนักกว่า — ใบหนึ่งมีเครื่องเป็นร้อย
  useEffect(() => {
    if (!target) return;
    let cancelled = false;
    (async () => {
      setSerialsLoading(true);
      try {
        const res = await getLicenseSerials({
          type: target.licenseType,
          licenseNo: target.currentLicenseNo
        });
        if (cancelled) return;
        setSerials(res?.rows || []);
        setSerialCounts({
          total: res?.total ?? 0,
          issued: res?.issued ?? 0,
          pending: res?.pending ?? 0
        });
      } catch {
        if (!cancelled) setSerials([]);
      } finally {
        if (!cancelled) setSerialsLoading(false);
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [target]);

  useEffect(() => {
    if (!target) return;
    let cancelled = false;
    (async () => {
      setLoading(true);
      setError('');
      try {
        const res = await getLicenseDetail({
          type: target.licenseType,
          licenseNo: target.currentLicenseNo
        });
        if (!cancelled) setData(res);
      } catch (err) {
        if (!cancelled) setError(err.message || 'โหลดรายละเอียดไม่สำเร็จ');
      } finally {
        if (!cancelled) setLoading(false);
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [target]);
  if (!target) return null;
  const detail = data?.detail || target;
  const ledgerRows = Number(data?.ledgerRows ?? 0);


  // ใบที่แบ่งโควต้าหลายประเทศ ตัวเลขสรุปใบเดียวเล่าได้ไม่ครบ ต้องกางรายประเทศ

  // ไฟล์บัญชีหมายเลขเครื่องหลายไฟล์ไม่มีคอลัมน์วันที่ออกใบอนุญาต
  // เมื่อไม่มีวันที่ ระบบคำนวณวันหมดอายุไม่ได้ และไม่มีอะไรให้แจ้งเตือน
  // จึงเปิดให้กรอกเองตรงนี้ กรอกครั้งเดียวได้ทั้งใบ
  async function saveIssueDate() {
    if (!issueDate || savingDate || !detail) return;
    setSavingDate(true);
    try {
      const res = await setLicenseIssueDate({
        type: detail.licenseType,
        licenseNo: detail.currentLicenseNo,
        issueDate
      });
      toastSuccess(res?.message || 'บันทึกแล้ว');
      setIssueDate('');
      await onChanged?.();
      onClose?.();
    } catch (err) {
      toastError(err.message || 'บันทึกไม่สำเร็จ');
    } finally {
      setSavingDate(false);
    }
  }

  return <ModalShell title="รายละเอียดใบอนุญาตนำเข้า" subtitle="Import License Detail" icon={<DocumentTextIcon className="size-7" />} onClose={onClose}>
      <div className="elp-form">
        {loading && <p className="wh-empty-cell">กำลังโหลดข้อมูล...</p>}
        {error && <p className="form-error elp-form-error" role="alert">{error}</p>}

        <section className="elp-panel">
          <h4 className="elp-section-title">
            <DocumentTextIcon className="size-5" /> ข้อมูลใบอนุญาต
          </h4>
          <dl className="elp-read">
            <ReadRow label="เลขที่ใบอนุญาตนำเข้า">
              <span className="elp-read-code elp-read-key">{detail.currentLicenseNo || DASH}</span>
            </ReadRow>
            <ReadRow label="ประเทศ">
              <CountryTag country={detail.country} dash={DASH} />
            </ReadRow>
            <ReadRow label="วันที่ออกใบอนุญาต">{formatThaiDate(detail.issueDate) || DASH}</ReadRow>
            <ReadRow label="วันหมดอายุ">{formatThaiDate(detail.expiryDate) || DASH}</ReadRow>
            <ReadRow label="สถานะ">{statusBadge(detail.status, detail.daysLeft)}</ReadRow>
            <ReadRow label="จำนวนเครื่อง">
              {detail.items > 0 ? `${detail.items} เครื่อง` : detail.quota > 0 ? `${detail.quota} เครื่อง` : DASH}
              {detail.completedItems > 0 && ` (เสร็จสิ้น ${detail.completedItems})`}
            </ReadRow>
          </dl>
        </section>

        <section className="elp-panel">
          <h4 className="elp-section-title">
            <CubeIcon className="size-5" /> หมายเลขเครื่อง (IT Controller)
          </h4>

          {serialsLoading && <p className="wh-empty-cell">กำลังโหลด...</p>}

          {!serialsLoading && serials.length === 0 && <p className="wh-empty-cell">
              ไม่พบเครื่องในทะเบียนของใบนี้ — ตรวจว่าอัปโหลดบัญชีแสดงหมายเลขเครื่องแล้วหรือยัง
            </p>}

          {!serialsLoading && serials.length > 0 && <>
              <div className="lo-serial-summary">
                <span className="lo-serial-stat">
                  จำนวน <b>{serialCounts.total}</b> เครื่อง
                </span>
                <span className="lo-serial-stat lo-serial-issued">
                  จ่ายแล้ว <b>{serialCounts.issued}</b> เครื่อง
                </span>
                <span className="lo-serial-stat lo-serial-pending">
                  ยังไม่จ่าย <b>{serialCounts.pending}</b> เครื่อง
                </span>
              </div>

              {/* ช่องค้นหาในรายการ — ใบหนึ่งมีได้ถึง 135 เครื่อง
                  การไล่หาทีละแถวในกรอบที่เลื่อนได้คือสิ่งที่คนทำไม่ไหว */}
              {serials.length > 12 && <input className="lo-serial-search" type="text" placeholder="ค้นหาในรายการนี้" value={serialQ} onChange={e => setSerialQ(e.target.value)} />}

              <div className="lo-serial-list">
                <div className="lo-serial-row lo-serial-head">
                  <span>#</span>
                  <span>หมายเลขเครื่อง</span>
                  <span>หมายเลขการผลิต</span>
                  <span className="lo-serial-state">สถานะ</span>
                </div>
                {shownSerials.map((sr, i) => <div className={'lo-serial-row' + (sr.issued ? ' is-issued' : '')} key={sr.serialNo}>
                    <span className="lo-serial-idx">{i + 1}</span>
                    <span className="lo-serial-no">{sr.serialNo}</span>

                    {/* เครื่องที่ยังไม่ได้กรอกหมายเลขการผลิตขึ้นขีด ไม่ใช่ช่องว่าง
                        จะได้แยกออกว่า "ไม่มีข้อมูล" กับ "คอลัมน์เลื่อนไปผิดช่อง" */}
                    <span className="lo-serial-prod">{sr.productionNo || DASH}</span>

                    <span className="lo-serial-state">
                      {sr.issued ? <>
                          <span className="lo-serial-chip is-done">จ่ายแล้ว</span>
                          {sr.machineNo && <span className="lo-serial-mc">{sr.machineNo}</span>}
                        </> : <span className="lo-serial-chip is-wait">ยังไม่จ่าย</span>}
                    </span>
                  </div>)}
                {shownSerials.length === 0 && <div className="lo-serial-row">
                    <span className="lo-serial-empty">ไม่พบเครื่องที่ตรงกับคำค้น</span>
                  </div>}
              </div>
            </>}
        </section>

        <div className="elp-modal-actions">
          <button type="button" className="elp-btn-cancel" onClick={onClose}>
            <XMarkIcon className="size-5" /> ปิด
          </button>
        </div>
      </div>
    </ModalShell>;
}

// ---------------------------------------------------------------------------
// หน้าหลัก
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// แท็บหลักของหน้า LOG — 4 ส่วนตามที่ออกแบบไว้
//
// แท็บใบอนุญาตนำเข้าคือทุกอย่างที่หน้านี้เคยมี (อัปโหลด สรุป ตรวจสอบ ตาราง)
// ไม่ได้ย้ายหรือตัดอะไรออก แค่ย้ายมาอยู่ใต้แท็บ
//
// ประวัติการต่ออายุไม่ได้เป็นแท็บของตัวเองแล้ว ย้ายไปอยู่ในหน้าต่างรายละเอียด
// ของใบนั้น ๆ เพราะคนเปิดมาดูใบไหน ก็อยากรู้ประวัติของใบนั้น ไม่ใช่ของทั้งระบบ
// ---------------------------------------------------------------------------

const LOG_TABS = [{
  key: 'import',
  label: 'ใบอนุญาตนำเข้า',
  en: 'Import License',
  icon: <ArrowDownTrayIcon className="size-5 log-tab-icon" />,
  headIcon: <ArrowDownTrayIcon className="size-5" />
}, {
  key: 'export',
  label: 'ใบอนุญาตนำออก',
  en: 'Export License',
  icon: <ReceiptPercentIcon className="size-5 log-tab-icon" />,
  headIcon: <ReceiptPercentIcon className="size-5" />
}];
// สามทางเข้าของกล่อง "ตรวจสอบและใช้งานใบอนุญาตนำออก"
//
// เรียงตามเลขที่คนมีอยู่ในมือตอนเปิดหน้านี้ ไม่ใช่ตามลำดับงาน
// เลขใบนำเข้าเป็นตัวตั้งต้นของทุกอย่างในระบบ จึงอยู่ทางแรก
const LOOKUP_MODES = [{
  key: 'import',
  label: 'ค้นจากใบอนุญาตนำเข้า',
  icon: <DocumentTextIcon className="size-5" />
}, {
  key: 'country',
  label: 'เลือกประเทศปลายทาง',
  icon: <GlobeAltIcon className="size-5" />
}, {
  key: 'serial',
  label: 'ค้นจากหมายเลขเครื่อง',
  icon: <MagnifyingGlassIcon className="size-5" />
}];

// codeSame: เทียบเลขใบแบบไม่สนขีดกับเว้นวรรค เหมือนที่ backend เทียบ
const codeSame = (a, b) => {
  const key = v => String(v ?? '').toUpperCase().replace(/[^A-Z0-9]/g, '');
  const ka = key(a);
  return ka !== '' && ka === key(b);
};

export default function LicenseOverviewPage() {
  const [mainTab, setMainTab] = useState('import');
  const [rows, setRows] = useState([]);
  const [summary, setSummary] = useState(null);

  // ตัวเลขบนการ์ดนับจากแถวที่อยู่ในตารางจริง ไม่ใช่ยอดรวมจาก backend
  //
  // backend นับรวมใบนำออกด้วย แต่ตารางนี้กรองเหลือเฉพาะใบนำเข้าแล้ว
  // ใช้ยอดรวมจึงได้ "หมดอายุแล้ว 8" ทั้งที่ทุกแถวในตารางขึ้นปกติ
  // นับเองจากแถวที่แสดงอยู่ ตัวเลขกับตารางจะตรงกันเสมอ
  const importStats = useMemo(() => {
    const out = { total: rows.length, nearExpiry: 0, expired: 0 };
    for (const r of rows) {
      if (r.status === 'EXPIRING') out.nearExpiry++;
      else if (r.status === 'EXPIRED') out.expired++;
    }
    return out;
  }, [rows]);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState('');
  const [typeFilter, setTypeFilter] = useState(TYPE_FILTER_ALL);
  const [statusFilter, setStatusFilter] = useState(STATUS_FILTER_ALL);
  const [search, setSearch] = useState('');
  // ผลการสืบ S/N — ช่อง "ดูข้อมูลใบเดียว" แยกจากช่องกรองตาราง คนละงานกัน
  const [lookupQ, setLookupQ] = useState('');
  const [lookupLoading, setLookupLoading] = useState(false);
  const [trace, setTrace] = useState(null);
  const [licTrace, setLicTrace] = useState(null);
  const [traceMiss, setTraceMiss] = useState(false);
  const [viaMachine, setViaMachine] = useState('');
  const [viaProduction, setViaProduction] = useState('');

  // ---------------------------------------------------------------------------
  // เลือกประเทศปลายทาง → เลือกใบอนุญาตนำออก
  //
  // ใบนำเข้า 1 ใบแบ่งโควต้าได้หลายประเทศ แต่ละประเทศมีเลขใบนำออกของตัวเอง
  // ถ้าให้พิมพ์เลขใบนำออกเองอย่างเดียว คนหยิบเลขของอีกประเทศไปใช้ได้โดยไม่รู้ตัว
  // บังคับเลือกประเทศก่อนเสมอ ตัวเลือกใบนำออกขั้นที่สองจึงกรองเหลือเฉพาะ
  // ประเทศที่เลือกไว้ หยิบผิดประเทศไม่ได้ตั้งแต่ต้นทาง
  const [licGroups, setLicGroups] = useState([]);
  const [licGroupsLoading, setLicGroupsLoading] = useState(false);

  // ตัวนับสั่งโหลดชีตต่ออายุใหม่ — ขยับเมื่อมีใบนำออกเพิ่มเข้ามาระหว่างอยู่หน้านี้
  // ไม่มีตัวนี้ ตัวเลือกใบนำเข้าจะยังเป็นชุดเดิมจนกว่าจะสลับแท็บหรือรีเฟรชหน้า
  const [licReload, setLicReload] = useState(0);
  const [addingImport, setAddingImport] = useState(false);
  const [lookupMode, setLookupMode] = useState('import');
  const [pickImport, setPickImport] = useState('');
  const [pickCountry, setPickCountry] = useState('');
  const [pickExport, setPickExport] = useState('');
  const [pickTrace, setPickTrace] = useState(null);
  const [pickLoading, setPickLoading] = useState(false);
  const [pickMiss, setPickMiss] = useState(false);

  const [country, setCountry] = useState(COUNTRY_ALL);
  const [pageSize, setPageSize] = useState(10);
  const [page, setPage] = useState(1);
  const [detailTarget, setDetailTarget] = useState(null);
  const [closingKey, setClosingKey] = useState(null);
  const [reopening, setReopening] = useState(false);
  const [deletingKey, setDeletingKey] = useState(null);
  const [clearing, setClearing] = useState(false);
  const [sources, setSources] = useState(null);
  // กดเสร็จสิ้น — เปลี่ยนสถานะทันที ไม่ถามซ้ำ
  //
  // ไม่ต้องมีกล่องยืนยัน เพราะการปิดใบไม่ได้ลบอะไร ไม่แตะ REMAIN และไม่แตะข้อมูล
  // เครื่องรายตัว เป็นแค่การบันทึกว่าคนตัดสินใจปิดงานใบนี้ กดพลาดก็กดยกเลิกปิดใบ
  // ได้ทันทีจากแถวเดียวกัน การถามซ้ำจึงเป็นการขวางงานโดยไม่ได้กันอะไรเลย
  async function closeRow(r) {
    const key = `${r.licenseType}-${r.currentLicenseNo}`;
    if (closingKey) return;
    setClosingKey(key);
    try {
      const res = await closeLicenseManually({
        type: r.licenseType,
        licenseNo: r.currentLicenseNo,
        note: '',
        // ยอดคงเหลือตอนกด เก็บไว้เป็นหลักฐานว่าปิดทั้งที่ของค้างอยู่เท่าไร
        remainAtClose: r.remain ?? 0
      });
      toastSuccess(res?.message || 'ปิดใบอนุญาตแล้ว');
      await load();
    } catch (err) {
      toastError(err.message || 'ปิดใบไม่สำเร็จ');
    } finally {
      setClosingKey(null);
    }
  }

  // ยกเลิกการปิดใบ — ทำจากแถวได้เลย ไม่ต้องเปิดกล่องยืนยัน
  // เพราะเป็นการ "ถอยกลับ" ซึ่งไม่ทำให้ข้อมูลหาย ต่างจากการกดปิด
  async function reopenRow(r) {
    if (reopening) return;
    setReopening(true);
    try {
      const res = await reopenLicenseManually({
        type: r.licenseType,
        licenseNo: r.currentLicenseNo
      });
      toastSuccess(res?.message || 'ยกเลิกปิดใบอนุญาต');
      await load();
    } catch (err) {
      toastError(err.message || 'ยกเลิกไม่สำเร็จ');
    } finally {
      setReopening(false);
    }
  }

  const load = useCallback(async () => {
    setLoading(true);
    setLoadError('');
    try {
      const overview = await getLicenseOverview();
      // แท็บนี้คือ "ใบอนุญาตนำเข้า" คอลัมน์จึงชื่อเลขใบอนุญาตนำเข้า
      // ถ้าปล่อยใบนำออกปนมาด้วย ชื่อคอลัมน์จะโกหก — ใบนำออกอยู่แท็บของตัวเองแล้ว
      setRows((overview?.rows || []).filter(r => r.licenseType === 'IMPORT'));
      setSummary(overview?.summary || null);
      setSources(overview?.sources || null);
    } catch (err) {
      setLoadError(err.message || 'โหลดข้อมูลไม่สำเร็จ');
    } finally {
      setLoading(false);
    }
  }, []);
  useEffect(() => {
    load();
  }, [load]);
  useEffect(() => {
    setPage(1);
  }, [typeFilter, statusFilter, search, pageSize, country]);

  useEffect(() => {
    const q = lookupQ.trim();

    // ขั้นต่ำ 2 ตัว — ของเดิมตั้งไว้ 8 ตัวโดยเดาว่าเลขเครื่องยาวเสมอ
    // แต่ในระบบมีเครื่องที่เลขสั้นกว่านั้นจริง เช่น IO12 YN13 พิมพ์ลงไปแล้ว
    // ระบบเงียบ ไม่ขึ้นทั้งผลและข้อความว่าไม่พบ เหมือนช่องค้นหาเสีย
    //
    // ยิงสั้นได้ไม่เปลือง เพราะฝั่ง backend จับแบบตรงตัวหลัง normalize
    // ไม่ได้จับแบบขึ้นต้นด้วย คำค้นสั้นจึงไม่ลากผลทั้งกองกลับมา
    // และยังหน่วง 350ms รอพิมพ์จบอยู่เหมือนเดิม
    if (q.length < 2) {
      setTrace(null);
      setLicTrace(null);
      setTraceMiss(false);
      setViaMachine('');
      setViaProduction('');
      setLookupLoading(false);
      return;
    }
    let alive = true;
    setLookupLoading(true);
    // หน่วงไว้ให้คนพิมพ์จบก่อน ไม่งั้นยิงทุกตัวอักษร
    const timer = setTimeout(async () => {
      try {
        const res = await lookupTrace(q);
        if (!alive) return;
        setTrace(res?.kind === 'serial' ? res.trace : null);
        // ค้นด้วยเลขเครื่องแล้วระบบย้อนไปหา S/N ให้ — บอกผู้ใช้ด้วยว่ามาจากเครื่องไหน
        // ไม่งั้นพิมพ์ MC# ลงไปแล้วได้การ์ด S/N กลับมา จะงงว่าเลขนี้มาจากไหน
        setViaMachine(res?.viaMachine || '');
        setViaProduction(res?.viaProduction || '');
        setLicTrace(res?.kind === 'license' ? res.license : null);
        setTraceMiss(false);
      } catch {
        if (!alive) return;
        setTrace(null);
        setLicTrace(null);
        setViaMachine('');
        setViaProduction('');
        setTraceMiss(true);
      } finally {
        if (alive) setLookupLoading(false);
      }
    }, 350);
    return () => {
      alive = false;
      clearTimeout(timer);
    };
  }, [lookupQ]);

  // โหลดทะเบียนใบอนุญาต (ชีตต่ออายุ) มาเท่าที่ต้องใช้สร้างตัวเลือก "ประเทศ → ใบนำออก"
  // ใช้ชุดเดียวกับที่แท็บใบนำออกอ่านอยู่แล้ว (groupLicenseRenewals ฝั่ง backend
  // แยกสายประเทศของใบนำเข้าแต่ละใบไว้ให้พร้อม พร้อมเลขใบนำออกล่าสุดของแต่ละสาย)
  // โหลดเฉพาะตอนเปิดแท็บใบนำออก ไม่ต้องยิงถ้าคนยังไม่ได้มาใช้งานส่วนนี้
  useEffect(() => {
    if (mainTab !== 'export') return;
    let cancelled = false;
    (async () => {
      setLicGroupsLoading(true);
      try {
        const data = await getImportLicenseOptions();
        if (!cancelled) setLicGroups(Array.isArray(data?.groups) ? data.groups : []);
      } catch {
        if (!cancelled) setLicGroups([]);
      } finally {
        if (!cancelled) setLicGroupsLoading(false);
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [mainTab, licReload]);

  // สายประเทศทั้งหมด จากทุกใบนำเข้า — เอาเฉพาะสายที่ออกใบนำออกแล้วจริง ๆ
  // สายที่ยังไม่ออกใบ (NO_LICENSE) ไม่มีเลขให้เลือก จึงตัดทิ้งตั้งแต่ขั้นนี้
  //
  // เก็บวันที่กับยอดคงเหลือมาด้วย เพราะการ์ดที่กางใบนำออกของใบนำเข้าใบเดียว
  // ต้องตอบได้ในแวบเดียวว่าฉบับไหนยังใช้ได้และเหลือของเท่าไหร่
  // ถ้าโชว์แค่เลขใบ คนต้องกดเข้าไปดูทีละฉบับเพื่อจะรู้ว่าควรใช้ฉบับไหน
  const exportBranches = useMemo(() => {
    const list = [];
    for (const g of licGroups) {
      for (const b of g.branches || []) {
        const exportNo = String(b.latestExportNo || '').trim();
        if (!exportNo) continue;
        list.push({
          importLicenseNo: g.importLicenseNo,
          country: b.country,
          exportLicenseNo: exportNo,
          status: b.status,
          daysLeft: b.daysLeft,
          issueDate: b.latestIssue,
          expireDate: b.latestExpire,
          stock: b.stock || 0,
          remain: b.remain || 0,

          // จำนวนเครื่องที่ลงทะเบียนไว้ของประเทศนี้ — ตัวเลขจากทะเบียนเครื่องจริง
          machines: b.machines || 0
        });
      }
    }
    return list;
  }, [licGroups]);

  // ทางที่ 1: ตัวเลือกใบนำเข้า — ติดประเทศปลายทางกับจำนวนเครื่องไว้ท้ายตัวเลือก
  //
  // สร้างจาก licGroups ตรง ๆ ไม่ใช่จาก exportBranches เพราะใบนำเข้าต้องเลือกได้
  // ตั้งแต่เพิ่งอัปไฟล์หรือเพิ่งกรอกฟอร์ม ซึ่งเป็นตอนที่ยังไม่มีใบนำออกสักใบ
  // (ใบนำออกเกิดจากฟอร์มเพิ่มใบอนุญาตนำออกทางเดียว ไม่ได้เกิดเองตอนนำเข้า)
  //
  // ถ้าบังคับว่าต้องมีใบนำออกก่อนถึงจะขึ้น คนที่เพิ่งนำเข้าของมาจะเปิดช่องนี้
  // แล้วเจอรายการว่าง ทั้งที่ใบนำเข้าอยู่ในระบบแล้ว
  const pickImportOptions = useMemo(() => {
    const list = [];
    for (const g of licGroups) {
      const no = String(g.importLicenseNo || '').trim();
      if (!no) continue;
      list.push({
        no,
        branches: (g.branches || []).filter(b => (b.machines || 0) > 0 || String(b.latestExportNo || '').trim())
      });
    }
    return list.sort((a, b) => a.no.localeCompare(b.no)).map(({ no, branches }) => ({
      value: no,
      label: no,
      suffix: <span className={`lo-pick-count ${branches.length > 1 ? 'is-multi' : ''}`}>
          {branches.map(b => {
          const n = b.machines || 0;
          const name = countryDisplay(b.country) || b.country || 'ไม่ระบุประเทศ';
          return n > 0 ? `${name} ${n} เครื่อง` : name;
        }).join(' · ')}
        </span>
    }));
  }, [licGroups]);

  // ใบนำออกทุกฉบับใต้ใบนำเข้าที่เลือกไว้ — เรียงตามชื่อประเทศให้ลำดับคงที่
  const importBranches = useMemo(() => {
    if (!pickImport) return [];
    const name = b => countryDisplay(b.country) || String(b.country || '');
    return exportBranches.filter(b => codeSame(b.importLicenseNo, pickImport)).sort((a, b) => name(a).localeCompare(name(b)));
  }, [exportBranches, pickImport]);

  // ขั้นที่ 1: ตัวเลือกประเทศปลายทาง — นับจำนวนใบนำออกที่มีของแต่ละประเทศกำกับไว้ด้วย
  const pickCountryOptions = useMemo(() => {
    const counts = new Map();
    for (const b of exportBranches) {
      const key = countryKey(b.country);
      if (key === COUNTRY_NONE) continue;
      counts.set(key, (counts.get(key) || 0) + 1);
    }
    return Array.from(counts.entries()).sort((a, b) => countryLabel(a[0]).localeCompare(countryLabel(b[0]))).map(([key, n]) => ({
      value: key,
      label: <span className="lo-pick-option">
          <CountryFlag country={key} />
          <span className="lo-pick-option-text">{countryLabel(key)}</span>
        </span>,
      suffix: <span className="lo-pick-count">{n} ใบ</span>
    }));
  }, [exportBranches]);

  // ขั้นที่ 2: ตัวเลือกใบนำออก — กรองเหลือเฉพาะประเทศที่เลือกไว้ในขั้นที่ 1 เท่านั้น
  // ใบนำเข้าใบเดียวกันอาจมีมากกว่าหนึ่งใบนำออกในประเทศเดียวกันไม่ได้ (คนละสาย)
  // แต่ใบนำเข้าคนละใบอาจส่งไปประเทศเดียวกันได้ จึงติดเลขใบนำเข้าไว้ท้ายตัวเลือกเสมอ
  const pickExportOptions = useMemo(() => {
    if (!pickCountry) return [];
    return exportBranches.filter(b => countryKey(b.country) === pickCountry).sort((a, b) => a.exportLicenseNo.localeCompare(b.exportLicenseNo)).map(b => ({
      value: b.exportLicenseNo,
      label: b.exportLicenseNo,
      suffix: <span className="lo-pick-suffix">นำเข้า {b.importLicenseNo}</span>
    }));
  }, [exportBranches, pickCountry]);

  // เลือกประเทศใหม่ — เลขใบนำออกที่เคยเลือกไว้อาจเป็นของประเทศเดิมที่ไม่เลือกแล้ว
  // ล้างทิ้งเสมอ บังคับให้เลือกใหม่จากรายการที่กรองแล้ว กันไม่ให้ค้างเลขผิดประเทศ
  function choosePickCountry(key) {
    setPickCountry(key);
    setPickExport('');
    setPickTrace(null);
    setPickMiss(false);
  }

  // เลือกใบนำเข้าใบใหม่ — ยังไม่เลือกใบนำออกให้เอง แม้ใบนั้นจะมีฉบับเดียว
  //
  // ตั้งใจให้คนต้องกดการ์ดเอง เพราะประเด็นของหน้านี้คือ "หยิบให้ตรงประเทศ"
  // ถ้าเด้งรายละเอียดขึ้นมาเองตั้งแต่ยังไม่ได้เลือก คนจะเคยชินกับการอ่านผลแรกที่เห็น
  // แล้ววันที่ใบนั้นแตกเป็นสองประเทศ เขาก็จะอ่านฉบับแรกเหมือนเดิมโดยไม่ทันสังเกต
  function choosePickImport(no) {
    setPickImport(no);
    setPickExport('');
    setPickTrace(null);
    setPickMiss(false);
  }
  function clearPick() {
    setPickImport('');
    setPickCountry('');
    setPickExport('');
    setPickTrace(null);
    setPickMiss(false);
  }

  // สลับวิธีค้น = เริ่มใหม่ทั้งหมด
  //
  // ถ้าปล่อยค่าเดิมค้างไว้ คนจะกดมาอีกแท็บแล้วเจอคำตอบของแท็บก่อนหน้ารออยู่
  // แล้วเข้าใจว่าเป็นผลของสิ่งที่ตัวเองเพิ่งกด ทั้งที่ยังไม่ได้กรอกอะไรในแท็บนี้เลย
  useEffect(() => {
    setPickImport('');
    setPickCountry('');
    setPickExport('');
    setPickTrace(null);
    setPickMiss(false);
    setLookupQ('');
  }, [lookupMode]);

  // เลือกใบนำออกแล้ว — ดึงรายละเอียดเต็มมาแสดงเป็นการ์ดตรวจสอบข้อมูลเดียวกับช่องค้นหา
  useEffect(() => {
    if (!pickExport) {
      setPickTrace(null);
      setPickMiss(false);
      return;
    }
    let alive = true;
    setPickLoading(true);
    (async () => {
      try {
        const res = await lookupTrace(pickExport);
        if (!alive) return;
        setPickTrace(res?.kind === 'license' ? res.license : null);
        setPickMiss(res?.kind !== 'license');
      } catch {
        if (!alive) return;
        setPickTrace(null);
        setPickMiss(true);
      } finally {
        if (alive) setPickLoading(false);
      }
    })();
    return () => {
      alive = false;
    };
  }, [pickExport]);

  // กรองฝั่ง client เพื่อให้สลับแท็บได้ทันทีโดยไม่ต้องยิง API ใหม่
  const filtered = useMemo(() => {
    // ตัวกรองทั้งสามชั้นทำงานร่วมกัน: ประเภทใบ + สถานะ + ประเทศ
    let list = rows.filter(r => matchTypeFilter(r, typeFilter) && matchStatusFilter(r, statusFilter) && matchCountryFilter(r, country));
    const term = search.trim().toLowerCase();
    if (term) {
      list = list.filter(r => [r.currentLicenseNo, r.originalLicenseNo, r.invoiceNo, r.country, r.model, ...(r.previousLicenseNos || [])].some(v => String(v || '').toLowerCase().includes(term)));
    }

    // เรียงตามคอลัมน์ "วันที่ออกใบอนุญาต" จากล่าสุดไปเก่าสุด
    //
    // ของเดิมเรียงมาจาก backend ตามเวลาที่แตะแถวล่าสุดแล้วต่อด้วยความเร่งด่วน
    // (ดู buildLicenseOverview) ซึ่งอ่านแล้วไม่รู้ว่าทำไมใบนี้อยู่เหนือใบนั้น
    // เพราะเวลาที่แตะแถวไม่ได้แสดงอยู่ในตาราง คนอ่านเห็นแต่คอลัมน์วันที่
    //
    // เรียงบนหน้าเว็บ ไม่ไปแก้ลำดับจาก backend เพราะลำดับความเร่งด่วนนั้น
    // ยังถูกใช้ที่อื่นอยู่ เช่น กระดิ่งแจ้งเตือนและสรุปหัวหน้า
    return [...list].sort((a, b) => {
      const ta = issueDateRank(a.issueDate);
      const tb = issueDateRank(b.issueDate);
      if (ta === tb) return String(a.currentLicenseNo || '').localeCompare(String(b.currentLicenseNo || ''));
      // ใบที่ยังไม่ระบุวันที่ ไปอยู่ท้ายสุดเสมอ ไม่ลอยขึ้นมาปนกับใบที่มีวันที่จริง
      if (ta == null) return 1;
      if (tb == null) return -1;
      return tb - ta;
    });
  }, [rows, typeFilter, statusFilter, search, country]);
  // ตัวเลือกประเทศ สร้างจากข้อมูลที่ผ่านตัวกรองประเภทและสถานะมาแล้ว
  // ไม่ใช่ยอดรวมทั้งระบบ — เลือก "ใบนำเข้า (2)" ไว้ แต่ประเทศยังขึ้น (5)
  // ผู้ใช้จะอ่านว่าตัวกรองไม่ทำงาน ทั้งที่ตารางกรองถูกแล้ว
  // "ไม่ระบุประเทศ" ดันไว้ท้ายสุดเสมอ เพราะไม่ใช่ชื่อประเทศ
  const countryOptions = useMemo(() => {
    const base = rows.filter(r => matchTypeFilter(r, typeFilter) && matchStatusFilter(r, statusFilter));
    const tally = new Map();
    let multi = 0;
    for (const r of base) {
      for (const key of countryKeys(r.country)) {
        tally.set(key, (tally.get(key) || 0) + 1);
      }
      if (isMultiCountry(r.country)) multi++;
    }
    // ประเทศที่เลือกค้างไว้ต้องอยู่ในรายการเสมอ แม้ตัวกรองอื่นจะทำให้เหลือ 0 ใบ
    // ไม่งั้นตัวเลือกจะหายไปเองแล้วเด้งกลับเป็นทุกประเทศโดยผู้ใช้ไม่ได้สั่ง
    if (country !== COUNTRY_ALL && country !== COUNTRY_MULTI && !tally.has(country)) {
      tally.set(country, 0);
    }
    const named = Array.from(tally.keys()).filter(k => k !== COUNTRY_NONE).sort((a, b) => a.localeCompare(b));
    const list = [{
      value: COUNTRY_ALL,
      label: `ทุกประเทศ (${base.length})`
    }, ...named.map(k => ({
      value: k,
      label: `${countryLabel(k)} (${tally.get(k)})`
    }))];
    // วางต่อจากรายประเทศ ก่อน "ไม่ระบุประเทศ" ที่ต้องอยู่ท้ายสุดเสมอ
    if (multi > 0 || country === COUNTRY_MULTI) {
      list.push({
        value: COUNTRY_MULTI,
        label: `${COUNTRY_MULTI_LABEL} (${multi})`
      });
    }
    if (tally.has(COUNTRY_NONE)) {
      list.push({
        value: COUNTRY_NONE,
        label: `${countryLabel(COUNTRY_NONE)} (${tally.get(COUNTRY_NONE)})`
      });
    }
    return list;
  }, [rows, typeFilter, statusFilter, country]);

  // ประเทศที่มีอยู่จริงในระบบ (ไม่สนตัวกรองอื่น) ใช้เช็กว่าค่าที่เลือกไว้ยังใช้ได้ไหม
  const knownCountries = useMemo(() => {
    const set = new Set([COUNTRY_ALL]);
    for (const r of rows) {
      for (const key of countryKeys(r.country)) set.add(key);
      if (isMultiCountry(r.country)) set.add(COUNTRY_MULTI);
    }
    return set;
  }, [rows]);

  // ประเทศที่เลือกไว้อาจหายไปหลังลบข้อมูล — ถอยกลับเป็นทุกประเทศ ไม่งั้นตารางจะว่างโดยไม่รู้สาเหตุ
  // เช็กกับข้อมูลทั้งหมด ไม่ใช่กับตัวเลือกที่กรองแล้ว เพราะแค่สลับประเภทใบ
  // ไม่ควรล้างประเทศที่ผู้ใช้ตั้งใจเลือกทิ้ง
  useEffect(() => {
    if (!knownCountries.has(country)) {
      setCountry(COUNTRY_ALL);
    }
  }, [knownCountries, country]);

  // จำนวนในแต่ละตัวเลือก คิดจากตัวกรองอีกชั้นที่เลือกไว้แล้ว
  //
  // เลือก "ใบนำเข้า" ไว้ ตัวเลือกสถานะจะบอกจำนวนเฉพาะใบนำเข้า
  // เลือก "ใกล้หมดอายุ" ไว้ ตัวเลือกประเภทก็จะบอกจำนวนเฉพาะใบที่ใกล้หมดอายุ
  // ตัวเลขจึงตรงกับสิ่งที่จะได้เห็นจริงหลังกด ไม่ใช่ยอดรวมทั้งระบบ

  const statusOptions = useMemo(() => STATUS_FILTER_OPTIONS.map(o => ({
    value: o.value,
    label: `${o.label} (${rows.filter(r => matchTypeFilter(r, typeFilter) && matchStatusFilter(r, o.value) && matchCountryFilter(r, country)).length})`
  })), [rows, typeFilter, country]);

  const totalPages = Math.max(1, Math.ceil(filtered.length / pageSize));
  const paged = filtered.slice((page - 1) * pageSize, page * pageSize);
  function goToPage(p) {
    setPage(Math.min(Math.max(1, p), totalPages));
  }

  // ลบใบอนุญาต 1 รายการ — ลบทั้งโซ่ (รายการเครื่อง + ประวัติต่ออายุ + ทะเบียน)
  // ถ้าลบแค่บางส่วน แถวเดิมจะโผล่กลับมาใหม่ เพราะภาพรวมสร้างจากหลายตารางรวมกัน
  async function handleDelete(row) {
    const key = `${row.licenseType}-${row.currentLicenseNo}`;
    if (deletingKey) return;
    const ok = await confirmDelete({
      title: `ลบใบอนุญาต ${row.currentLicenseNo}?`,
      confirmText: 'ลบใบอนุญาต'
    });
    if (!ok) return;
    setDeletingKey(key);
    try {
      const res = await deleteLicenseOverviewEntry({
        type: row.licenseType,
        licenseNo: row.currentLicenseNo
      });
      toastSuccess(res?.message || 'ลบแล้ว');
      // แถวที่สแกนผ่านไปแล้วจะลบไม่ได้ — ต้องบอกผู้ใช้ ไม่ใช่เงียบ ๆ
      if (res?.skipped?.length > 0) {
        toastError(`มี ${res.skipped.length} รายการที่สแกนผ่านแล้ว ลบไม่ได้ — ยังอยู่ในระบบ`);
      }
      await load();
    } catch (err) {
      toastError(err.message || 'ลบไม่สำเร็จ');
    } finally {
      setDeletingKey(null);
    }
  }

  // ---------------------------------------------------------------------------
  // ลบข้อมูลใบนำเข้าทั้งหมด (ไฟล์ Import)
  //
  // ของเดิมกดปุ่มแล้วได้กล่องให้เลือกขอบเขตก่อน 4 ตัวเลือก (Import / Export /
  // Renewal / ทั้งหมด) ซึ่งงานจริงใช้อยู่ตัวเดียวคือไฟล์ Import
  // สามตัวที่เหลือจึงเป็นแค่ด่านให้กดผ่าน และยังเป็นด่านที่กดพลาดแล้วลบผิดก้อนได้
  //
  // ตอนนี้กดปุ่มแล้วขึ้น popup ยืนยันชั้นเดียว (ตกลง / ยกเลิก) แล้วลบเลย
  async function handleClear() {
    if (clearing) return;
    const ok = await confirmDelete({
      title: 'ต้องการลบข้อมูลใบนำเข้าทั้งหมด',
      text: 'ข้อมูลใบนำเข้า (ไฟล์ Import) จะถูกลบออกทั้งหมด',
      confirmText: 'ตกลง'
    });
    if (!ok) return;
    setClearing(true);
    try {
      const res = await clearLicenseOverview(CLEAR_SCOPE.IMPORT);
      toastSuccess(res?.message || 'ลบข้อมูลใบนำเข้าแล้ว');
      await load();
      // ลบไปแล้วแต่ตารางยังมีแถวเหลือ = ใบเหล่านั้นมาจากไฟล์ Export/Renewal ที่ยังอยู่
      // ต้องบอกตรง ๆ ไม่งั้นจะดูเหมือนปุ่มลบไม่ทำงาน
      if (res?.remaining > 0) {
        toastError(`ยังเหลือ ${res.remaining} ใบในตาราง เพราะมาจากไฟล์ Export / Renewal ที่ไม่ได้ลบรอบนี้`);
      }
    } catch (err) {
      toastError(err.message || 'ลบข้อมูลไม่สำเร็จ');
    } finally {
      setClearing(false);
    }
  }

  const tabMeta = LOG_TABS.find(t => t.key === mainTab) || LOG_TABS[0];
  return <AppShell navItems={WH_NAV_ITEMS} roleLabel="Warehouse">
      <div className="log-page">
      {/* หัวหน้าเหลือแถวเดียว ซ้ายเป็นชื่อส่วนที่เปิดอยู่ ขวาเป็นแท็บ
          ของเดิมมุมซ้ายเป็นชื่อหมวด ใบอนุญาตนำเข้า-ส่งออก ซึ่งซ้ำกับชื่อส่วนที่อยู่แถวล่าง
          ย้ายชื่อส่วนขึ้นมาแทน แถวหัวเรื่องตัวใหญ่จึงไม่ต้องมี
          ปุ่มรีเฟรช/ล้างข้อมูล ย้ายลงไปอยู่ท้ายแถวกรองตาราง */}
      <header className="log-head">
        <div className="log-head-bar">
          <span className="log-head-brand">
            <span className="log-head-icon">{tabMeta.headIcon}</span>
            <span className="log-head-brand-text">
              <span className="log-head-brand-th">{tabMeta.label}</span>
              <span className="log-head-brand-en">{tabMeta.en}</span>
            </span>
          </span>

          {/* แท็บที่เลือกอยู่ขึ้นเป็นสี ไม่ใช่ขีดเส้นใต้ */}
          <nav className="log-tabs" aria-label="ส่วนงานใบอนุญาต">
            {LOG_TABS.map(t => <button key={t.key} type="button" className={`log-tab ${mainTab === t.key ? 'is-active' : ''}`} aria-current={mainTab === t.key ? 'page' : undefined} onClick={() => setMainTab(t.key)}>
                {t.icon}
                <span className="log-tab-label">{t.label}</span>
                {t.soon && <span className="log-tab-soon">เร็ว ๆ นี้</span>}
              </button>)}
          </nav>
        </div>
      </header>

      {mainTab === 'export' && <>
      {/* ตรวจสอบข้อมูล อยู่ฝั่งใบนำออก เพราะคำถามที่คนถามคือ
          ใบนำเข้าใบนี้ออกไปด้วยใบนำออกใบไหน ซึ่งเป็นเรื่องของฝั่งนี้
          ฝั่งใบนำเข้าเก็บแค่ข้อมูลใบนำเข้าอย่างเดียว */}
      {/* ช่องดูข้อมูลใบเดียว แยกจากช่องกรองตารางด้านล่าง เพราะทำคนละอย่าง
          ช่องกรองย่อแถวในตารางให้แคบลง ส่วนช่องนี้ดึงใบเดียวขึ้นมากางรายละเอียด
          วางไว้ใต้การ์ดสรุป เพราะเป็นคำถามแรกที่คนเปิดหน้านี้มาถาม
          ไม่ใช่สิ่งที่ค่อยนึกได้ตอนเลื่อนลงไปถึงตาราง */}
      <div className="lo-lookup">
        <div className="lo-lookup-head">
          <span className="lo-lookup-icon">
            <ShieldCheckIcon className="size-5" />
          </span>
          <span className="lo-lookup-head-text">
            <span className="lo-lookup-head-th">ตรวจสอบและใช้งานใบอนุญาตนำออก</span>
          </span>
        </div>

        {/* สามทางเข้า ไม่ใช่สามขั้นตอน — เลือกทางที่ตรงกับเลขที่มีอยู่ในมือ
            ของเดิมมีสองทาง (ประเทศ→ใบนำออก กับ หมายเลขเครื่อง) ต่อกันด้วยเส้นคั่น "หรือ"
            ซึ่งอ่านไม่ออกว่าเป็นทางเลือกคนละแบบ พอเป็นแท็บจะเห็นพร้อมกันทั้งสามทาง
            และเห็นว่าทำทีละทาง */}
        <nav className="lo-lookup-modes" aria-label="วิธีค้นหาใบอนุญาตนำออก">
          {LOOKUP_MODES.map(m => <button key={m.key} type="button" className={`lo-lookup-mode ${lookupMode === m.key ? 'is-active' : ''}`} aria-current={lookupMode === m.key ? 'true' : undefined} onClick={() => setLookupMode(m.key)}>
              {m.icon}
              <span className="lo-lookup-mode-th">{m.label}</span>
            </button>)}
        </nav>

        {/* ทางที่ 1: กรอกเลขใบนำเข้า แล้วกางใบนำออกทุกฉบับที่ออกจากใบนั้น
            ใบนำเข้า 1 ฉบับออกใบนำออกได้มากกว่าหนึ่งฉบับ คนละประเทศกัน
            ถ้าโชว์ฉบับเดียวตามที่ระบบคิดว่า "ล่าสุด" อีกฉบับจะหายไปเงียบ ๆ
            แล้วคนจะนึกว่าประเทศนั้นยังไม่มีใบ ทั้งที่มีอยู่และใช้ได้ */}
        {lookupMode === 'import' && <>
          {/* ทางนี้มีขั้นเดียว จึงไม่มีเลขขั้นกำกับ
              เลข 1 ที่ไม่มี 2 ตามมา อ่านแล้วเหมือนยังมีอะไรให้ทำต่ออีก */}
          <div className="lo-pick-steps">
            <div className="lo-pick-step">
              <div className="lo-pick-step-body">
                <label className="lo-pick-step-label" htmlFor="lo-pick-import">
                  กรอกหรือเลือกเลขใบอนุญาตนำเข้า
                </label>
                <SelectField id="lo-pick-import" value={pickImport} onChange={choosePickImport} options={pickImportOptions} searchable searchPlaceholder="พิมพ์เลขใบนำเข้า..." disabled={licGroupsLoading || pickImportOptions.length === 0} placeholder={licGroupsLoading ? 'กำลังโหลด...' : pickImportOptions.length ? '— เลือกใบอนุญาตนำเข้า —' : 'ยังไม่มีใบนำเข้าในระบบ'} />
              </div>
            </div>

            {pickImport && <button type="button" className="lo-lookup-clear lo-pick-clear" onClick={clearPick}>
                ล้าง
              </button>}
          </div>

          {pickImport && <div className="lo-branches">
              {/* มีใบอยู่แล้วไม่ต้องมีคำบรรยายนำ การ์ดข้างล่างบอกเองว่ามีกี่ฉบับและของประเทศไหน
                  เหลือไว้เฉพาะตอนไม่มีใบเลย เพราะตรงนั้นไม่มีการ์ดให้ดู ถ้าไม่บอกจะเหมือนหน้าค้าง */}
              {importBranches.length === 0 && <p className="lo-branches-note">
                  ใบอนุญาตนำเข้า <strong>{pickImport}</strong> ยังไม่มีใบอนุญาตนำออก — เพิ่มได้ที่ปุ่ม เพิ่มใบอนุญาตนำออก
                </p>}

              {importBranches.length > 0 && <ul className="lo-branch-list">
                  {importBranches.map(b => {
                const on = codeSame(b.exportLicenseNo, pickExport);
                return <li key={`${b.country}-${b.exportLicenseNo}`}>
                      <button type="button" className={`lo-branch ${on ? 'is-on' : ''}`} aria-pressed={on} onClick={() => setPickExport(on ? '' : b.exportLicenseNo)}>
                        <span className="lo-branch-top">
                          {/* ใช้ CountryTag ไม่ใช่ธงใบเดียว เพราะสายหนึ่งครอบได้หลายประเทศ
                              ในไฟล์เขียนรวมกันไว้ เช่น "INDONESIA , MALAYSIA" */}
                          <span className="lo-branch-country">
                            <CountryTag country={b.country} dash="ไม่ระบุประเทศ" />
                          </span>
                          <StatusBadge status={b.status} daysLeft={b.daysLeft} inline />
                        </span>

                        <span className="lo-branch-no">{b.exportLicenseNo}</span>

                        <span className="lo-branch-facts">
                          <span className="lo-branch-fact">
                            <i>วันที่ออกใบ</i>
                            <b>{formatThaiDate(b.issueDate) || DASH}</b>
                          </span>
                          <span className="lo-branch-fact">
                            <i>วันหมดอายุ</i>
                            <b>{formatThaiDate(b.expireDate) || DASH}</b>
                          </span>
                          <span className="lo-branch-fact">
                            <i>คงเหลือ</i>
                            <b className={b.remain <= 0 ? 'is-out' : ''}>
                              {b.remain}{b.stock > 0 ? ` / ${b.stock}` : ''} เครื่อง
                            </b>
                          </span>

                        </span>

                        <span className="lo-branch-cta">{on ? 'กำลังดูฉบับนี้' : 'ดูรายละเอียด'}</span>
                      </button>
                    </li>;
              })}
                </ul>}
            </div>}
        </>}

        {/* ทางที่ 2: บังคับเลือกประเทศปลายทางก่อนเสมอ แล้วค่อยเลือกใบนำออก
            ใบนำเข้าใบเดียวแตกได้หลายประเทศ คนละเลขใบนำออกกันคนละสาย
            เลือกประเทศก่อนจึงตัดตัวเลือกใบนำออกของประเทศอื่นออกไปตั้งแต่ต้นทาง
            หยิบเลขผิดประเทศไม่ได้ เพราะมันไม่อยู่ในรายการให้เลือกตั้งแต่แรก */}
        {lookupMode === 'country' && <div className="lo-pick-steps">
          <div className="lo-pick-step">
            <span className="lo-pick-step-no">1</span>
            <div className="lo-pick-step-body">
              <label className="lo-pick-step-label" htmlFor="lo-pick-country">
                เลือกประเทศปลายทาง
              </label>
              <SelectField id="lo-pick-country" value={pickCountry} onChange={choosePickCountry} options={pickCountryOptions} searchable={pickCountryOptions.length > 8} searchPlaceholder="พิมพ์ชื่อประเทศ..." disabled={licGroupsLoading || pickCountryOptions.length === 0} placeholder={licGroupsLoading ? 'กำลังโหลด...' : pickCountryOptions.length ? '— เลือกประเทศปลายทาง —' : 'ยังไม่มีใบนำออกในระบบ'} />
            </div>
          </div>

          <span className="lo-pick-arrow" aria-hidden="true">
            <ChevronRightIcon className="size-4" />
          </span>

          <div className="lo-pick-step">
            <span className="lo-pick-step-no">2</span>
            <div className="lo-pick-step-body">
              <label className="lo-pick-step-label" htmlFor="lo-pick-export">
                เลือกใบอนุญาตนำออก
              </label>
              <SelectField id="lo-pick-export" value={pickExport} onChange={setPickExport} options={pickExportOptions} searchable={pickExportOptions.length > 8} searchPlaceholder="พิมพ์เลขใบนำออก..." disabled={!pickCountry} placeholder={!pickCountry ? 'เลือกประเทศก่อน' : pickExportOptions.length ? '— เลือกใบอนุญาตนำออก —' : 'ไม่มีใบนำออกของประเทศนี้'} />
            </div>
          </div>

          {(pickCountry || pickExport) && <button type="button" className="lo-lookup-clear lo-pick-clear" onClick={clearPick}>
              ล้าง
            </button>}
        </div>}

        {lookupMode !== 'serial' && pickLoading && <span className="lo-lookup-hint lo-pick-hint">กำลังตรวจสอบ...</span>}

        {lookupMode !== 'serial' && pickExport && !pickLoading && <div className="lo-lookup-result">
            {pickTrace ? <LicenseTraceCard license={pickTrace} query={pickExport} /> : pickMiss && <div className="lo-line lo-line-empty">
                ไม่พบรายละเอียดของใบนำออก <strong>{pickExport}</strong>
              </div>}
          </div>}

        {/* ทางที่ 3: มีแต่ตัวเครื่องอยู่ในมือ ไม่รู้ว่ามันอยู่ใต้ใบไหน */}
        {lookupMode === 'serial' && <>
          <div className="lo-lookup-row">
            <div className="lo-lookup-field">
              <input id="lo-lookup-input" className="lo-lookup-input" type="text" value={lookupQ} onChange={e => setLookupQ(e.target.value)} placeholder="พิมพ์หมายเลขเครื่อง (S/N) หรือ (MC#) หรือ (IMEI)" aria-label="ค้นหาด้วยหมายเลขเครื่อง" />
              {lookupLoading && <span className="lo-lookup-hint">กำลังค้นหา...</span>}
            </div>
            {(trace || licTrace || lookupQ.trim()) && <button type="button" className="lo-lookup-clear" onClick={() => setLookupQ('')}>
                ล้าง
              </button>}
          </div>

          {/* ผลลัพธ์อยู่ในกล่องเดียวกับช่องค้น ไม่ได้แยกเป็นการ์ดข้างล่าง
              เพราะมันคือคำตอบของช่องนี้ ไม่ใช่เนื้อหาอีกส่วนของหน้า */}
          {(trace || licTrace || traceMiss) && <div className="lo-lookup-result">
              <SerialTraceCard trace={trace} notFound={traceMiss} serial={lookupQ.trim()} viaMachine={viaMachine} viaProduction={viaProduction} />
              <LicenseTraceCard license={licTrace} query={lookupQ.trim()} />
            </div>}
        </>}
      </div>

      <ExportLicensePanel />
      </>}

      {mainTab === 'import' && <>
      {loadError && <p className="form-error" role="alert">
          {loadError}
        </p>}

      <UploadPanel onUploaded={load} onManualAdd={() => setAddingImport(true)} />

      {/* ใช้การ์ดชุดเดียวกับหน้า Stock IT Controller ไม่ได้ก๊อปสไตล์มาเขียนซ้ำ
          แก้ที่เดียวจะเปลี่ยนทั้งสองหน้า */}
      <div className="sic-stats">
        {[{
        th: 'ใบอนุญาตนำเข้า',
        en: 'Import Licenses',
        value: importStats.total,
        tone: 'plain',
        icon: <DocumentTextIcon className="size-5" />
      }, {
        th: 'ใกล้หมดอายุ',
        en: 'Near Expiry',
        value: importStats.nearExpiry,
        tone: 'warn',
        icon: <ClockIcon className="size-5" />
      }, {
        th: 'หมดอายุแล้ว',
        en: 'Expired',
        value: importStats.expired,
        tone: 'danger',
        icon: <XCircleIcon className="size-5" />
      }].map(s => <div className={`sic-stat sic-stat-${s.tone}`} key={s.th}>
            <span className="sic-stat-icon">{s.icon}</span>
            <span className="sic-stat-text">
              <span className="sic-stat-th">{s.th}</span>
              <span className="sic-stat-en">{s.en}</span>
            </span>
            <span className="sic-stat-value">
              {s.value ?? 0}
              <span className="sic-stat-unit">ใบ</span>
            </span>
          </div>)}
      </div>

      {/* แถวกรองตาราง ช่องค้นหายาวสุดอยู่ซ้าย ตามด้วยตัวกรองที่มีไอคอนกำกับ
          แล้วปิดท้ายด้วยปุ่มรีเฟรช/ล้างข้อมูลที่ย้ายลงมาจากหัวหน้า
          จำนวนรายการต่อหน้าย้ายไปอยู่กับแถบแบ่งหน้าใต้ตาราง ซึ่งเป็นเรื่องเดียวกัน */}
      <div className="lo-toolbar">
        <div className="lo-search">
          <MagnifyingGlassIcon className="size-5 lo-search-icon" />
          <input className="lo-search-input" type="text" placeholder="ค้นหาเลขที่ใบอนุญาตนำเข้า / อินวอยซ์ / ประเทศ / รุ่น ..." value={search} onChange={e => setSearch(e.target.value)} />
        </div>

        <div className="lo-filter-chip">
          <GlobeAltIcon className="size-5 lo-filter-chip-icon" />
          <span className="lo-filter-chip-label">ประเทศ :</span>
          <SelectField value={country} onChange={setCountry} options={countryOptions} searchable={countryOptions.length > 8} searchPlaceholder="พิมพ์ชื่อประเทศ..." />
        </div>

        <div className="lo-filter-chip">
          <FunnelIcon className="size-5 lo-filter-chip-icon" />
          <span className="lo-filter-chip-label">สถานะ :</span>
          <SelectField value={statusFilter} onChange={setStatusFilter} options={statusOptions} />
        </div>

        <div className="lo-head-actions">
          <button className="wh-modal-cancel" onClick={load} disabled={loading}>
            <ArrowPathIcon className="size-4" /> รีเฟรช
          </button>
          <button className="wh-modal-cancel lo-clear-btn" onClick={handleClear} disabled={loading || clearing}>
            <TrashIcon className="size-4" /> {clearing ? 'กำลังลบ...' : 'ลบข้อมูล'}
          </button>
        </div>
      </div>

      <div className="wh-table-card">
        <table className="wh-table">
          <thead>
            <tr>
              <th>ลำดับ</th>
              <th>เลขใบอนุญาตนำเข้า</th>
              <th>เลขอินวอยซ์นำเข้า</th>
              <th>ประเทศ</th>
              <th>จำนวนเครื่อง</th>
              <th>วันที่ออกใบอนุญาต</th>
              <th>วันหมดอายุ</th>
              <th>สถานะ / จำนวนวัน</th>
              <th></th>
            </tr>
          </thead>
          <tbody>
            {loading && <tr>
                <td colSpan={9} className="wh-empty-cell">
                  กำลังโหลดข้อมูล...
                </td>
              </tr>}
            {!loading && paged.map((r, i) => {
              const rowKey = `${r.licenseType}-${r.currentLicenseNo}`;
              const busy = deletingKey === rowKey;
              return <tr key={rowKey}>
                  <td className="wh-cell-head" data-label="ลำดับ">
                    {(page - 1) * pageSize + i + 1}
                  </td>
                  <td className="il-mono" data-label="เลขใบอนุญาตนำเข้า">
                    <strong>{r.currentLicenseNo}</strong>
                  </td>
                  <td className="il-mono" data-label="เลขอินวอยซ์นำเข้า">{r.invoiceNo || DASH}</td>
                  <td data-label="ประเทศ">{r.country ? countryDisplay(r.country) : DASH}</td>
                  <td className="lo-cell-num" data-label="จำนวนเครื่อง">
                    {r.items > 0 ? <>
                        <strong>{r.items}</strong> เครื่อง
                        {r.completedItems > 0 && <span className="lo-done-count">เสร็จสิ้น {r.completedItems}/{r.items}</span>}
                      </> :
                  /* ใบที่รู้จักจากชีตต่ออายุอย่างเดียว ยังไม่มีไฟล์รายการเครื่อง
                     ใช้ TOTAL (โควต้า) เป็นจำนวนเครื่องแทน พร้อมบอกที่มาไว้ใต้ตัวเลข */
                  r.quota > 0 ? <>
                        <strong>{r.quota}</strong> เครื่อง
                      </> : DASH}
                    {/* REMAIN ยังเท่ากับ STOCK = ไม่เคยตัดของออกจากใบนี้เลยสักเครื่อง
                        ต่างจาก "รายการคงค้าง" ที่ตัดไปบ้างแล้วเหลือเศษขายไม่ออก */}
                  </td>
                  <td data-label="วันที่ออกใบอนุญาต">{formatThaiDate(r.issueDate)}</td>
                  <td data-label="วันหมดอายุ">{formatThaiDate(r.expiryDate)}</td>
                  <td data-label="สถานะ / จำนวนวัน">
                    {statusBadge(r.status, r.daysLeft)}
                    {licenseDaysHint(r.status, r.daysLeft) && <span className="lo-days">{licenseDaysHint(r.status, r.daysLeft)}</span>}
                    {/* ใบนำออกใต้ใบนำเข้านี้หมดอายุครบทุกสายแล้ว แต่ใบนำเข้ายังใช้ได้และของยังค้าง
                        สถานะของใบจะขึ้นว่า "ปกติ" ตามวันหมดอายุของตัวมันเอง ซึ่งอ่านแล้วเข้าใจผิดได้
                        ว่าไม่มีอะไรต้องทำ ทั้งที่ตอนนี้ส่งของไม่ได้จริง ๆ เพราะไม่มีใบนำออกที่ใช้ได้ */}
                    {/* ไม่ขึ้นบรรทัดบอกว่าใครกดปิดในตาราง ช่องนี้แคบและอ่านเร็ว
                        ใครปิดตอนไหนด้วยเหตุผลอะไร ดูได้ที่ปุ่มรายละเอียดและใน audit log */}
                    {/* ยังไม่ได้กรอก REMAIN = ยังไม่รู้ด้วยซ้ำว่าของค้างเท่าไร
                        คนละเรื่องกับ "ยังไม่เสร็จสิ้น" ซึ่งรู้ยอดแล้วแต่ของยังไม่หมด
                        อย่างหลังแก้ด้วยการกดปิดใบ อย่างนี้แก้ด้วยการไปกรอกตัวเลข */}
                    {/* ยอดที่คนกรอกไม่ตรงกับที่ระบบนับจากการสแกนจ่ายของจริง
                        ไม่บอกว่าฝั่งไหนผิด เพราะผิดได้ทั้งคู่ — คนกรอกพลาด หรือ WH ลืมสแกน
                        บอกแค่ว่าต่างกันเท่าไร ให้คนไปตรวจเอง */}
                  </td>
                  <td className="wh-cell-action">
                    {/* ใช้ปุ่มชุดเดียวกับตารางใบนำออก สองตารางนี้อยู่คนละแท็บของหน้าเดียวกัน
                        คนสลับไปมาตลอด ปุ่มคนละแบบทำให้รู้สึกเหมือนคนละระบบ */}
                    <div className="elp-actions">
                      {/* กดปิดงานเอง — ใบที่ของยังค้างแต่คนหน้างานรู้ว่าจบแล้ว
                          ระบบปิดให้เองได้ทางเดียวคือของบนใบหมดจริง (REMAIN = 0)
                          ที่เหลือต้องมีคนตัดสินใจ เพราะ "หมดอายุ" กับ "งานจบ" คนละเรื่องกัน
                          ใบที่เสร็จสิ้นไปแล้วไม่ต้องมีปุ่มนี้ ไม่มีอะไรให้กดซ้ำ */}
                      {!r.manualClosed && r.status !== 'COMPLETED' && <button type="button" className="elp-btn-row" onClick={() => closeRow(r)} disabled={busy || reopening || !!closingKey} title={`ปิดงานใบ ${r.currentLicenseNo}`}>
                          <CheckCircleIcon className="size-4" /> {closingKey === rowKey ? 'กำลังบันทึก...' : 'เสร็จสิ้น'}
                        </button>}
                      {/* ปิดไปแล้วก็ต้องถอยกลับได้ ไม่งั้นกดพลาดครั้งเดียวแก้ไม่ได้ */}
                      {r.manualClosed && <button type="button" className="elp-btn-row" onClick={() => reopenRow(r)} disabled={busy || reopening} title={`ยกเลิกการปิดใบ ${r.currentLicenseNo}`}>
                          <ArrowPathIcon className="size-4" /> ยกเลิกปิดใบ
                        </button>}
                      <button type="button" className="elp-btn-row" onClick={() => setDetailTarget(r)} disabled={busy}>
                        <EyeIcon className="size-4" /> รายละเอียด
                      </button>
                      <button type="button" className="elp-btn-row elp-btn-row-del" onClick={() => handleDelete(r)} disabled={busy} title={`ลบใบอนุญาต ${r.currentLicenseNo}`}>
                        <TrashIcon className="size-4" /> {busy ? 'กำลังลบ...' : 'ลบ'}
                      </button>
                    </div>
                  </td>
                </tr>;
            })}
            {!loading && filtered.length === 0 && <tr>
                <td colSpan={9} className="wh-empty-cell">
                  {rows.length === 0 ? 'ยังไม่มีข้อมูลใบอนุญาต — อัปโหลดไฟล์ด้านบนก่อน' : 'ไม่พบรายการตามตัวกรอง'}
                </td>
              </tr>}
          </tbody>
        </table>
      </div>

      {!loading && filtered.length > 0 && <div className="tsf-pagination">
          <div className="lo-page-info">
            <div className="tsf-history-pagesize">
              <div className="wh-pagesize-select">
                <SelectField value={pageSize} onChange={setPageSize} options={[{
              value: 10,
              label: '10'
            }, {
              value: 25,
              label: '25'
            }, {
              value: 50,
              label: '50'
            }, {
              value: 100,
              label: '100'
            }]} />
              </div>
              รายการต่อหน้า
            </div>
            <span className="wh-subtitle" style={{
          fontSize: 13
        }}>
              แสดง {(page - 1) * pageSize + 1}–{Math.min(page * pageSize, filtered.length)} จาก{' '}
              {filtered.length} รายการ
            </span>
          </div>
          <div className="tsf-pagination-buttons">
            <button className="wh-modal-cancel" onClick={() => goToPage(1)} disabled={page === 1}>
              <ChevronDoubleLeftIcon className="size-4" />
            </button>
            <button className="wh-modal-cancel" onClick={() => goToPage(page - 1)} disabled={page === 1}>
              <ChevronLeftIcon className="size-4" />
            </button>
            <span className="tsf-pagination-current">
              {page} / {totalPages}
            </span>
            <button className="wh-modal-cancel" onClick={() => goToPage(page + 1)} disabled={page === totalPages}>
              <ChevronRightIcon className="size-4" />
            </button>
            <button className="wh-modal-cancel" onClick={() => goToPage(totalPages)} disabled={page === totalPages}>
              <ChevronDoubleRightIcon className="size-4" />
            </button>
          </div>
        </div>}

      <LicenseDetailModal target={detailTarget} onClose={() => setDetailTarget(null)} onChanged={load} />


      {addingImport && <AddImportLicenseModal onClose={() => setAddingImport(false)} onSaved={() => {
      setAddingImport(false);
      load();
      setLicReload(n => n + 1);
    }} />}
      </>}
      </div>
    </AppShell>;
}