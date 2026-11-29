# UC-01 Onboarding

> Nguồn: [BRD](../NGHIEP_VU_COT_LOI_BABOK.md) · [Bounded Context](../02_bounded_context.md) · [Tactical Design](../03_ddd_tactical_design.md)

**Actor**: `User` (người tập) · `System` (AI Coach / AI Camera / AI Nutrition)  
**Format mỗi Use Case**: Precondition → Main Flow → Alternative Flow → Error / Edge Cases → Postcondition → Domain Events

---

### UC-01.1 RegisterUser

| | |
|---|---|
| **Actor** | User |
| **Precondition** | User chưa có tài khoản. |

**Main Flow**
1. User cung cấp Email hoặc SĐT.
2. System gửi OTP xác thực.
3. User nhập OTP hợp lệ.
4. System tạo tài khoản, trả về session token.

**Alternative Flow**
- A1: Đăng ký qua Google / Apple / Facebook — System nhận OAuth token, tạo tài khoản liên kết.

**Error / Edge Cases**
- E1: OTP sai 3 lần → khóa 15 phút.
- E2: SĐT/Email đã tồn tại → trả lỗi `ACCOUNT_ALREADY_EXISTS`.
- E3: OTP hết hạn (5 phút) → yêu cầu gửi lại.

**Postcondition**: Tài khoản `User` được tạo với trạng thái `Incomplete`. `ActiveCoachEnabled = false`.

**Domain Events**: —

---

### UC-01.2 CompleteHealthProfile

| | |
|---|---|
| **Actor** | User |
| **Precondition** | User đã đăng nhập. Onboarding chưa kết thúc (`onboarding_finished_at` trống). |

**Main Flow**
1. User đi qua các bước: mục tiêu; cân nặng và trình độ; chiều cao, ngày sinh, giới tính, mục tiêu cân nặng; lịch rảnh `available_slots`; dụng cụ `available_equipment` và nhóm cơ ưu tiên; chấn thương; phong cách coach. Bước nào cũng bỏ qua được.
2. Mỗi bước được lưu ngay khi user bấm Tiếp hoặc Bỏ qua (`SaveHealthProfile`). Trường không gửi giữ nguyên giá trị đã lưu; hệ thống không tự điền giá trị nào.
3. System tính hai danh sách còn thiếu: `missing_for_plan` (mục tiêu, trình độ, lịch rảnh, dụng cụ, cân nặng) và `missing_for_menu` (mục tiêu, cân nặng, chiều cao, ngày sinh, giới tính). `ProfileCompletionRate` chỉ còn dùng cho thanh tiến độ.
4. Bước cuối hoặc "Hoàn thành sau" gửi `finish_onboarding`: System ghi `onboarding_finished_at` (một lần). Nếu `missing_for_plan` rỗng, System phát `ProfileCompleted`.

**Alternative Flow**
- A1: User bỏ qua một bước — dữ liệu của bước đó để trống, Home nhắc "Hoàn thiện hồ sơ" và mở lại onboarding ở các bước còn thiếu. Khi hồ sơ sau đó đủ cho lịch tập, System phát `ProfileCompleted`.
- A2: User khai báo chấn thương cũ hoặc bệnh lý mãn tính — Chuyển tiếp thực hiện **UC-01.3 ReportInjury** để ghi nhận vào hồ sơ.

**Error / Edge Cases**
- E1: Giá trị cân nặng / chiều cao không hợp lệ (< 0, > 500 kg, > 300 cm) hoặc ngày sinh sai định dạng → từ chối lưu (`INVALID_ARGUMENT`). Giá trị 0 nghĩa là "chưa nhập".
- E2: `missing_for_plan` còn mục → không sinh lộ trình; `missing_for_menu` còn mục → không sinh thực đơn.

**Postcondition**: Các trường user đã nhập được lưu (chiều cao trên `profile.users`, cân nặng trong `body_metrics`). `ProfileCompleted` được phát khi onboarding đã kết thúc và hồ sơ vừa đủ cho lịch tập.  
> *`SaveHealthProfileHandler` gọi `UserProfileRepository.Save()` và ghi event vào outbox cùng transaction.*

**Domain Events**: `ProfileUpdated` (kèm `changed_fields`), `ProfileCompleted`

---

### UC-01.3 ReportInjury

| | |
|---|---|
| **Actor** | User |
| **Precondition** | User đã đăng nhập. |

**Main Flow**
1. User chọn vùng cơ bị thương (ví dụ: `Shoulder`, `Knee`) và mô tả ngắn.
2. System thêm `Injury` vào `User` với trạng thái `Active`.
3. System phát `InjuryReported` để `Coaching Context` loại bỏ bài tập tác động vùng đó.

**Alternative Flow**
- A1: User báo đã hồi phục → System cập nhật `Injury.status = Recovered`, phát `InjuryRecovered`.

**Error / Edge Cases**
- E1: Vùng cơ chọn không hợp lệ (không có trong danh sách) → từ chối.

**Postcondition**: `Injury` được ghi nhận. Giáo án sắp tới sẽ không chứa bài tập tác động vùng chấn thương.

**Domain Events**: `InjuryReported` | `InjuryRecovered`

---

### UC-01.4 UpdateUserProfile

| | |
|---|---|
| **Actor** | User |
| **Precondition** | User đã đăng nhập. Hồ sơ đã hoàn thiện. |

**Main Flow**
1. User cập nhật các trường thông tin trong Profile (`primary_goal`, `available_equipment`, `preferred_muscle_groups`, `available_slots`).
2. System cập nhật thông tin và phát `ProfileUpdated`.
3. `Coaching Context` nhận `ProfileUpdated` và tự động kích hoạt Re-generation (FR-AC-06) cho các `SessionPlan` bắt đầu từ ngày tập tiếp theo.

**Domain Events**: `ProfileUpdated`
