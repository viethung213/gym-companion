# FITAI — Bounded Context

> Nguồn: [Đặc tả Yêu cầu Nghiệp vụ Cốt lõi BABOK](./NGHIEP_VU_COT_LOI_BABOK.md)

---

## 1. Tổng quan

| # | Context | Câu hỏi nghiệp vụ | Phân loại |
|---|---|---|---|
| 1 | User Profile | "Tôi là ai? Thể trạng ra sao?" | Supporting |
| 2 | Coaching & Planning | "Tôi nên tập gì? Khi nào điều chỉnh?" | Core |
| 3 | Workout Execution & Motion | "Tôi tập thế nào? Tư thế đúng/sai và lịch sử tập?" | Core |
| 4 | Nutrition | "Tôi ăn gì hôm nay?" | Core |
| 5 | Exercise | "Danh mục bài tập chuẩn gồm những gì?" | Supporting |
| 6 | Gamification | "Tôi tích lũy được bao nhiêu nỗ lực, cấp độ và chuỗi ngày?" | Supporting |

> Notification và Auth là Shared Infrastructure Services, không phải Bounded Context nghiệp vụ.

---

## 2. Đặc Tả Từng Bounded Context

### 1. User Profile Context
- **Trách nhiệm**: Xác thực tài khoản, quản lý chỉ số cơ thể và lịch sử (cân nặng, % mỡ, số đo, ảnh tiến trình), quản lý chấn thương, dụng cụ có sẵn (`available_equipment`), mục tiêu chính (`primary_goal`), nhóm cơ ưu tiên (`preferred_muscle_groups`), và khung giờ rảnh (`available_slots`). [FR-UM-01, FR-UM-02, FR-PT-01]
- **Không trách nhiệm**: Không tính Fitness Score, không sinh lộ trình, không chạy timer buổi tập.
- **Aggregates**: `User`, `BodyMetricsHistory`
- **Quy tắc nghiệp vụ**:
  - BR-UM-01: Lộ trình chỉ được tạo khi onboarding đã kết thúc và hồ sơ đủ mục tiêu, trình độ, lịch rảnh, dụng cụ, cân nặng; thực đơn khi đủ mục tiêu, cân nặng, chiều cao, ngày sinh, giới tính.
- **Context liên quan**:
  - Cung cấp `BiologicalMetrics`, `Injury`, `PrimaryGoal`, `AvailableEquipment`, `PreferredMuscleGroups`, `AvailableSlots` cho `Coaching` và `Nutrition`.
  - Lắng nghe Event `BodyMetricUpdated` từ `Workout Execution` để cập nhật lịch sử chỉ số.

---

### 2. Coaching & Planning Context
- **Trách nhiệm**: Lập lộ trình 4 tuần, lịch tuần, giáo án JIT chi tiết; thực thi thích ứng (Signal B1–B4, CR cuối chu kỳ); quản lý phong cách Coach và nhắc lịch. [FR-AC-01 → FR-AC-07, FR-UM-04]
- **Không trách nhiệm**: Không ghi nhận thực tế buổi tập, không đếm rep, không tính 1RM.
- **Aggregates**: `Roadmap` (Aggregate Root quản lý 4 `WeekPlan`, 28 `DayPlan` và các `SessionPlan`)
- **Domain Services**: `AdaptiveCoachEngine`, `OverloadValidator`
- **Quy tắc nghiệp vụ**:
  - [BR-AC-01](NGHIEP_VU_COT_LOI_BABOK.md#L132)
  - [BR-AC-02](NGHIEP_VU_COT_LOI_BABOK.md#L133)
  - [BR-AC-03](NGHIEP_VU_COT_LOI_BABOK.md#L138)
  - [BR-AC-04](NGHIEP_VU_COT_LOI_BABOK.md#L139)
  - [BR-AC-05](NGHIEP_VU_COT_LOI_BABOK.md#L140)
  - [BR-AC-06](NGHIEP_VU_COT_LOI_BABOK.md#L141)
  - [BR-AC-07](NGHIEP_VU_COT_LOI_BABOK.md#L142)
  - [BR-AC-08](NGHIEP_VU_COT_LOI_BABOK.md#L143)
  - [BR-AC-09](NGHIEP_VU_COT_LOI_BABOK.md#L144)
- **Context liên quan**:
  - Đọc `BiologicalMetrics`, `Injury`, `PrimaryGoal`, `AvailableEquipment`, `PreferredMuscleGroups`, `AvailableSlots` từ `User Profile`.
  - Đọc thông tin bài tập được quản lý bởi `Workout Execution & Motion`.
  - Lắng nghe `WorkoutSessionCompleted` (nghiệm thu COMPLETED) và `WorkoutSessionAborted` (chuyển ABORTED khi timeout/hủy) từ `Workout Execution`.
  - Gọi Shared Infrastructure để gửi Push Notification.

---

### 3. Workout Execution & Motion Context
- **Trách nhiệm**: Thực thi buổi tập (timer, nhạc, video hướng dẫn), đếm rep/ROM/Form Score bằng AI Camera, chấm điểm đúng/sai của tư thế, ghi log tập luyện thực tế (AI/Phi AI), quản lý cấu hình AI bài tập (PoseTemplate, RepCountingRules), lưu dữ liệu thô và đo PR (1RM). [FR-WL-01 → FR-WL-03, FR-CC-01 → FR-CC-05, FR-PT-02]
- **Không trách nhiệm**: Không sinh giáo án tập luyện tuần/ngày, không quản lý lịch sử chỉ số cơ thể của profile, không chạy logic thích ứng lộ trình, không quản lý danh mục bài tập chuẩn.
- **Aggregates**: `WorkoutSession`, `WorkoutPerformance`, `MotionSpecification`
- **Domain Services**: `TrainingLoadGuard`
- **Quy tắc nghiệp vụ**:
  - BR-CC-01: Rep hợp lệ khi ROM ≥ 70%.
  - BR-CC-02: Frame skeleton hợp lệ < 50% → đánh dấu "Không đạt chuẩn xác thực".
  - BR-WL-01: Cảnh báo 90'/180', tự đóng sau 240' không tương tác → Anomalous Session.
  - BR-WL-02: Tải lượng > 250% trung bình 5 buổi gần nhất → yêu cầu xác nhận (xử lý bởi `TrainingLoadGuard`).
  - BR-WL-03: Bài phi AI không ghi Form Score (N/A).
- **Context liên quan**:
  - Lấy `WorkoutPrescription` từ `Coaching`.
  - Tham chiếu danh mục bài tập từ Exercise.
  - Phát `WorkoutSessionCompleted` cho `Coaching` và `BodyMetricUpdated` cho `User Profile`.

---

### 4. Nutrition Context
- **Trách nhiệm**: Tính calo/macro (Mifflin-St Jeor), gợi ý thực đơn ngày theo 3 mức ngân sách, chống lặp thực phẩm, tư vấn định lượng tự nấu/ăn ngoài và ghi nhật ký bữa ăn, quản lý danh mục thực phẩm chuẩn (Food Library) nội bộ. [FR-NU-01 → FR-NU-04]
- **Không trách nhiệm**: Không gợi ý giáo án hay lịch tập luyện.
- **Aggregates**: `NutritionPlan`, `MealHistory`, `FoodItem`
- **Quy tắc nghiệp vụ**:
  - BR-NU-01: Thực đơn tối thiểu 1,200 kcal/ngày.
  - BR-NU-02: Khóa protein 7 ngày, tinh bột 5 ngày, chủ đề món 3 ngày.
  - BR-NU-03: Luôn kèm đề xuất sản phẩm đối tác nếu có.
  - BR-NU-04: Thực phẩm mới phải qua trạng thái `PendingApproval` → Admin duyệt → `Active` mới được sử dụng.
- **Context liên quan**:
  - Đọc `BiologicalMetrics` từ `User Profile` để tính TDEE.

---

### 5. Exercise Context
- **Trách nhiệm**: Quản lý danh mục bài tập chuẩn (Exercise Library), kiểm soát vòng đời bài tập từ khi tạo nháp đến khi phê duyệt để đưa vào sử dụng trong toàn hệ thống. [FR-WL-04]
- **Không trách nhiệm**: Không đếm rep, không ghi log buổi tập, không tính TDEE, không gợi ý thực đơn hay kế hoạch tập luyện, không quản lý thực phẩm.
- **Aggregates**: `Exercise`
- **Quy tắc nghiệp vụ**:
  - BR-CAT-01: Bài tập mới phải qua trạng thái `PendingApproval` → Admin duyệt → `Active` mới được sử dụng.
- **Context liên quan**:
  - Cung cấp dữ liệu bài tập cho `Coaching` để lên kế hoạch và cho `Workout Execution` để tham chiếu.

---

### 6. Gamification Context
- **Trách nhiệm**: Quản lý điểm kinh nghiệm XP, cấp độ trọn đời (`UserXp`), chuỗi ngày tập liên tục (`UserStreak`), ví tiền thể thao FitCoins (`UserWallet`, `coin_ledger`), và cung cấp Bảng xếp hạng toàn hệ thống theo điểm XP (XP Leaderboard Read Model). 100% củng cố tích cực (Positive Reinforcement, Zero Penalties).
- **Không trách nhiệm**: Không đếm rep/set hay chấm điểm tư thế (thuộc `Workout Execution`), không tính macro calo hay sinh thực đơn (thuộc `Nutrition`), không quản lý phòng đấu real-time hay đồ thị bạn bè (thuộc `Social`).
- **Aggregates**: `UserXp`, `UserStreak`, `UserWallet`
- **Context liên quan**:
  - Lắng nghe sự kiện hoàn thành buổi tập `WorkoutSessionCompleted` và kỷ lục mới `NewPersonalRecordAchieved` từ `Workout Execution`.
  - Lắng nghe sự kiện đạt mục tiêu ngày `DailyNutritionGoalAchieved` từ `Nutrition`.
  - Phát CloudEvents ra bus: `xpEarned`, `userLeveledUp`, `streakAdvanced`, `streakReset`, `coinsEarned`, `coinsSpent`.

---

## 3. Context Map

```mermaid
graph TD
    UP["User Profile"]
    CP["Coaching & Planning"]
    WEM["Workout Execution & Motion"]
    NU["Nutrition"]
    EX["Exercise"]
    GA["Gamification"]

    UP -- "BiologicalMetrics, Injury" --> CP
    UP -- "BiologicalMetrics" --> NU

    EX -- "Exercise (ID ref)" --> CP
    EX -- "Exercise (ID ref)" --> WEM

    CP -- "WorkoutPrescription" --> WEM

    WEM -- "WorkoutSessionCompleted" --> CP
    WEM -- "BodyMetricUpdated" --> UP
    WEM -- "WorkoutSessionCompleted, NewPersonalRecordAchieved" --> GA
    NU -- "DailyNutritionGoalAchieved" --> GA

    style CP fill:#e6f3ff,stroke:#4a90d9
    style WEM fill:#e6ffe6,stroke:#4a9d4a
    style NU fill:#fff3e6,stroke:#d9904a
    style UP fill:#ffe6e6,stroke:#d94a4a
    style EX fill:#f9f9f9,stroke:#999
    style GA fill:#f5eeff,stroke:#8e44ad
```
