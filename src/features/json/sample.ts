/**
 * 示例 JSON：一份接口返回的订单。各种类型都有（字符串、整数、小数、负数、科学计数法、布尔、null、
 * 空数组、空对象），对象和数组嵌了几层，字符串里有换行和引号，还有一段转义过的 JSON（试「去转义」）。
 */
export const sampleJson = `{
  "code": 0,
  "message": "ok",
  "requestId": "7f3c9a2e-5b1d-4e8a-9c6f-0d2b4a8e1f37",
  "timestamp": 1765503000000,
  "data": {
    "order": {
      "id": "SO20261212001",
      "status": "paid",
      "createdAt": "2026-12-12T09:30:00+08:00",
      "paid": true,
      "coupon": null,
      "amount": {
        "total": 268.5,
        "discount": -20,
        "currency": "CNY",
        "taxRate": 6.5e-2
      },
      "customer": {
        "name": "张三",
        "phone": "138****0000",
        "vip": false,
        "address": { "city": "上海", "street": "示例路 88 号", "zip": "200000" }
      },
      "items": [
        { "sku": "BK-1024", "title": "《JSON 入门》", "price": 59.9, "qty": 2, "tags": ["图书", "编程"] },
        { "sku": "MG-0007", "title": "马克杯 \\"Hello\\"", "price": 39, "qty": 1, "tags": [] },
        {
          "sku": "KB-8848",
          "title": "机械键盘",
          "price": 129.7,
          "qty": 1,
          "tags": ["外设"],
          "gift": { "title": "键帽", "price": 0 }
        }
      ],
      "remark": "请工作日送达\\n到了先打电话",
      "extra": "{\\"channel\\":\\"app\\",\\"version\\":\\"5.2.1\\",\\"ab\\":[1,3]}"
    },
    "pagination": { "page": 1, "size": 20, "total": 1 }
  },
  "errors": [],
  "meta": {}
}
`;
