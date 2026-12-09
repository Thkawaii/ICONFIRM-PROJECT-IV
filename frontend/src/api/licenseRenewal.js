import { apiFetch, API_BASE_URL, getToken } from './client.js';
import { uploadImportLicense } from './importLicense.js';

// ทะเบียนใบอนุญาต (ชีต "ต่ออายุ")
export function getLicenseRenewals({
  keyword = '',
  status = ''
} = {}) {
  const params = new URLSearchParams();
  if (keyword) params.set('keyword', keyword);
  if (status && status !== 'all') params.set('status', status);
  const qs = params.toString();
  return apiFetch(`/license-renewal${qs ? `?${qs}` : ''}`);
}
export function getLicenseRenewalAlerts() {
  return apiFetch('/license-renewal/alerts');
}

// แก้ / ลบแถวทะเบียนใบอนุญาตจากในระบบ
// เป็นการแก้ชั่วคราว มีผลจนกว่าจะอัปไฟล์รอบถัดไป เพราะไฟล์ Excel คือความจริงของตารางนี้
export function updateLicenseRenewal(id, payload) {
  return apiFetch(`/license-renewal/${id}`, {
    method: 'PATCH',
    body: JSON.stringify(payload)
  });
}
export function deleteLicenseRenewal(id) {
  return apiFetch(`/license-renewal/${id}`, {
    method: 'DELETE'
  });
}

// ---------------------------------------------------------------------------
// เพิ่มใบอนุญาตนำออก และต่ออายุ จากในระบบ
//
// ประเทศปลายทางไม่ได้ให้พิมพ์เอง — ดึงจากใบอนุญาตนำเข้าที่เลือก
// getImportLicenseOptions คืนใบนำเข้าทั้งหมดพร้อมประเทศของแต่ละใบมาในรอบเดียว
// หน้าเว็บจึงกรองประเทศได้ทันทีตอนเลือกใบ ไม่ต้องยิงซ้ำ
// ---------------------------------------------------------------------------

export function getImportLicenseOptions() {
  return apiFetch('/license-renewal/import-options');
}

// payload: { importLicenseNo, exportLicenseNo, country, qty, issueDate, expireDate }
export function createLicenseExport(payload) {
  return apiFetch('/license-renewal', {
    method: 'POST',
    body: JSON.stringify(payload)
  });
}

// payload: { exportLicenseNo, issueDate, expireDate }
// ต่ออายุ = ออกใบใหม่ต่อจากใบเดิมในสายประเทศเดิม ไม่ใช่แก้ใบเดิม ประวัติจึงเห็นทั้งโซ่
export function renewLicenseExport(id, payload) {
  return apiFetch(`/license-renewal/${id}/renew`, {
    method: 'POST',
    body: JSON.stringify(payload)
  });
}
export async function uploadLicenseRenewal(file) {
  const token = getToken();
  const formData = new FormData();
  formData.append('file', file);
  const res = await fetch(`${API_BASE_URL}/license-renewal/upload`, {
    method: 'POST',
    headers: token ? {
      Authorization: `Bearer ${token}`
    } : {},
    body: formData
  });
  const data = await res.json().catch(() => null);
  if (!res.ok) throw new Error(data?.message || `Upload failed (${res.status})`);
  return data;
}

// อัปโหลดไฟล์เดียว → ระบบอ่านให้ทั้งชีตใบอนุญาตนำเข้าและชีตต่ออายุ
// ชีตไหนไม่มีในไฟล์ก็ข้ามไป ไม่ทำให้ทั้งชุดล้มเหลว
//
// ไม่มีส่วนใบอนุญาตนำออกแล้ว ไฟล์ Serial Allocation อัปแยกที่หน้าใบอนุญาตนำออก
const PARTS = [{
  key: 'renewal',
  label: 'ทะเบียนใบอนุญาต (ต่ออายุ)',
  run: uploadLicenseRenewal,
  count: d => d?.imported
}, {
  key: 'import',
  label: 'ใบอนุญาตนำเข้า (Import)',
  run: uploadImportLicense,
  count: d => d?.imported ?? d?.created ?? d?.inserted
}];
// อัปไฟล์รอบเดียว ฝั่งเซิร์ฟเวอร์ลงให้ครบทุกชีตในคำขอเดียว
// ไฟล์ใหญ่จะเร็วขึ้นชัดเจน เพราะเดิมไฟล์เดียวกันถูกส่งขึ้นไปหลายรอบ
export async function uploadLicenseWorkbook(file) {
  try {
    return await uploadWorkbookOnce(file);
  } catch (err) {
    // เซิร์ฟเวอร์รุ่นเก่ายังไม่มี endpoint นี้ — ถอยไปใช้วิธีเดิม ยิงทีละชีต
    if (err?.status === 404) return uploadWorkbookPerSheet(file);
    throw err;
  }
}

async function uploadWorkbookOnce(file) {
  const token = getToken();
  const formData = new FormData();
  formData.append('file', file);
  const res = await fetch(`${API_BASE_URL}/license-upload/workbook`, {
    method: 'POST',
    headers: token ? {
      Authorization: `Bearer ${token}`
    } : {},
    body: formData
  });
  const data = await res.json().catch(() => null);
  if (!res.ok && !Array.isArray(data?.parts)) {
    const err = new Error(data?.message || `Upload failed (${res.status})`);
    err.status = res.status;
    throw err;
  }
  return (data?.parts || []).map(p => ({
    key: p.key,
    label: p.label,
    ok: !!p.ok,
    count: p.count ?? null,
    message: p.message || ''
  }));
}

async function uploadWorkbookPerSheet(file) {
  const results = [];
  for (const part of PARTS) {
    try {
      const data = await part.run(file);
      results.push({
        key: part.key,
        label: part.label,
        ok: true,
        count: part.count(data) ?? null,
        message: data?.message || ''
      });
    } catch (err) {
      results.push({
        key: part.key,
        label: part.label,
        ok: false,
        count: null,
        message: err.message || 'อัปโหลดไม่สำเร็จ'
      });
    }
  }
  return results;
}

// ---------------------------------------------------------------------------
// รายงานใบอนุญาตที่ยังคงเหลือ (Excel)
//
// ใช้ fetch ตรงเพราะ apiFetch แปลงผลเป็น JSON ซึ่งใช้กับไฟล์ไม่ได้
// ---------------------------------------------------------------------------

export async function exportLicenseRemaining() {
  const token = getToken();
  const res = await fetch(`${API_BASE_URL}/license-renewal/export`, {
    headers: token ? {
      Authorization: `Bearer ${token}`
    } : {}
  });
  await assertOk(res);

  const blob = await res.blob();
  await assertXlsx(blob);

  const url = window.URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = `license-remaining-${Date.now()}.xlsx`;
  document.body.appendChild(a);
  a.click();
  a.remove();
  window.URL.revokeObjectURL(url);
}

// assertOk: ถ้าเซิร์ฟเวอร์ตอบไม่สำเร็จ ให้ใช้ข้อความของเซิร์ฟเวอร์เอง
//
// เซิร์ฟเวอร์รู้เหตุผลจริง เช่น "ยังไม่มีข้อมูลในระบบ" หรือ "ไม่พบเส้นทางนี้"
// ถ้าหน้าเว็บเดาเอง จะได้ข้อความที่ไม่ตรงกับสิ่งที่เกิดขึ้นจริง
export async function assertOk(res) {
  if (res.ok) return;
  let msg = '';
  try {
    const data = await res.clone().json();
    msg = data?.message || '';
  } catch {
    // ไม่ใช่ JSON — ปล่อยให้ไปใช้ข้อความสำรองข้างล่าง
  }
  throw new Error(msg || `ดาวน์โหลดไม่สำเร็จ (${res.status})`);
}

// assertXlsx: ดูว่าที่ได้มาเป็นไฟล์ Excel จริงไหมก่อนจะเซฟ
//
// สถานะ 200 ไม่ได้แปลว่าได้ไฟล์ ถ้าเซิร์ฟเวอร์ยังเป็นเวอร์ชันเก่าที่ไม่มีเส้นทางนี้
// ตัวเว็บจะคืนหน้าเว็บมาแทน ซึ่งเซฟเป็น .xlsx ได้แต่เปิดไม่ขึ้น
// เช็กลายเซ็น PK ต้นไฟล์ (xlsx คือ zip) จะได้บอกสาเหตุได้แทนที่จะเงียบ
export async function assertXlsx(blob) {
  const head = new Uint8Array(await blob.slice(0, 4).arrayBuffer());
  if (head[0] === 0x50 && head[1] === 0x4b) {
    return;
  }
  const text = await blob.slice(0, 300).text();
  if (text.trimStart().startsWith('<')) {
    throw new Error('เซิร์ฟเวอร์ยังเป็นเวอร์ชันเก่า ยังไม่มีฟังก์ชันนี้ — ต้อง build backend ใหม่แล้วเปิดใหม่');
  }
  throw new Error('ไฟล์ที่ได้ไม่ใช่ Excel ที่ถูกต้อง — ' + text.slice(0, 120));
}
