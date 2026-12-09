import { apiFetch } from './client.js';
export function getQAConfirmedTable() {
  return apiFetch('/qa/confirmed');
}

// รายการสแกนของ WH (QA อ่านอย่างเดียว)
export function getQAWHRows() {
  return apiFetch('/qa/wh');
}

// รายการประกอบของ MFG (QA อ่านอย่างเดียว)
export function getQAMFGRows() {
  return apiFetch('/qa/mfg');
}

// หมายเลขการผลิต (Manufacture Serial) ของแต่ละหมายเลขเครื่อง
//
// มาจากบัญชีแสดงหมายเลขเครื่องที่แนบกับใบอนุญาตนำเข้า ซึ่งเก็บคู่กันอยู่แล้ว
// หน้า QA เอามาจับคู่กับ S/N ที่ WH สแกนและที่ MFG ประกอบ
export function getQAManufactureSerials() {
  return apiFetch('/qa/manufacture-serial');
}
