import { apiFetch, getToken, API_BASE_URL } from './client.js';
import { assertOk, assertXlsx } from './licenseRenewal.js';

// ---------------------------------------------------------------------------
// Stock IT Controller — ยอดคงเหลือ และการตัดสต็อกตาม Invoice
//
// ยอดคงเหลือมาจากชุดข้อมูลเดียวกับแท็บใบอนุญาตนำออก ไม่ได้แยกเก็บอีกที่
// สองหน้าจึงไม่มีทางโชว์ยอดไม่ตรงกัน
// ---------------------------------------------------------------------------

// คืน { rows, summary: { total, used, remain } }
export function getITControllerStock() {
  return apiFetch('/it-controller/stock');
}

export function getITControllerDeductions() {
  return apiFetch('/it-controller/deductions');
}

// payload: { renewalId, invoiceNo, invoiceDate, qty, remark }
export function createITControllerDeduction(payload) {
  return apiFetch('/it-controller/deductions', {
    method: 'POST',
    body: JSON.stringify(payload)
  });
}

// แก้ไขรายการที่ตัดไปแล้ว — เผื่อกรณีพิมพ์ผิด
//
// payload: { invoiceNo, invoiceDate, qty, units, remark } — ส่งมาเฉพาะช่องที่แก้
// ช่องที่ไม่ส่งจะคงค่าเดิมไว้ ปลายทางขยับยอดคงเหลือด้วย "ส่วนต่าง" ของจำนวน
// ไม่ได้เขียนยอดทับ จึงไม่กลบรายการที่คนอื่นตัดไปหลังจากนี้
export function updateITControllerDeduction(id, payload) {
  return apiFetch(`/it-controller/deductions/${id}`, {
    method: 'PATCH',
    body: JSON.stringify(payload)
  });
}

// ยกเลิกรายการตัด = คืนยอดกลับเข้าใบเดิมแล้วลบประวัติแถวนั้น
export function deleteITControllerDeduction(id) {
  return apiFetch(`/it-controller/deductions/${id}`, {
    method: 'DELETE'
  });
}

// โหลดไฟล์ Excel — ทำแบบเดียวกับ exportUploadData ของเดิม
// ใช้ fetch ตรงเพราะ apiFetch แปลงผลเป็น JSON ซึ่งใช้กับไฟล์ไม่ได้
export async function exportITControllerStock() {
  const token = getToken();
  const res = await fetch(`${API_BASE_URL}/it-controller/export`, {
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
  a.download = `it-controller-stock-${Date.now()}.xlsx`;
  document.body.appendChild(a);
  a.click();
  a.remove();
  window.URL.revokeObjectURL(url);
}

// รายชื่อเครื่อง IT Controller ใต้ใบอนุญาตนำเข้าใบหนึ่ง
// บอกด้วยว่าตัวไหนถูกตัดไปแล้ว และตัวไหนเลือกไม่ได้เพราะอะไร
export function getITControllerUnits(importLicenseNo) {
  const params = new URLSearchParams({ importLicenseNo });
  return apiFetch(`/it-controller/units?${params.toString()}`);
}

// Invoice ใบนี้จ่าย IT Controller ของใบนำเข้าใบนั้นไปกี่เครื่อง
//
// ยอดมาจากบันทึกการจ่ายของจริง (part_checks) ซึ่งเก็บเลขที่ Invoice ไว้ตอนจ่าย
// คืน qty = ที่ยังตัดได้ และ issued = ที่จ่ายไปทั้งหมด
//
// ฟอร์มตัดสต็อกไม่ได้ใช้แล้ว — เลขที่ Invoice ตอนตัดเป็นเลขใหม่ของรอบที่จ่ายออก
// ซึ่งยังไม่เคยมีในบันทึกการจ่าย จึงค้นไม่เจอเป็นปกติ ฟอร์มเปลี่ยนไปติ๊กหมายเลขเครื่องแทน
// เก็บไว้สำหรับการสืบย้อนว่า Invoice ใบหนึ่งเคยจ่ายเครื่องตัวไหนออกไปบ้าง
export function getITControllerInvoice(importLicenseNo, invoiceNo) {
  const params = new URLSearchParams({ importLicenseNo, invoiceNo });
  return apiFetch(`/it-controller/invoice?${params.toString()}`);
}
