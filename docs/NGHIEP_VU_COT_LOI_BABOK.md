# ĐẶC TẢ YÊU CẦU NGHIỆP VỤ CỐT LÕI (CORE BRD) - FITAI
### TIÊU CHUẨN: BABOK® GUIDE V3.0 Compliant | Phiên bản: 1.20.0

---

## KIỂM SOÁT TÀI LIỆU
- **Mã tài liệu**: FITAI-BRD-CORE-001 | **Ngày hiệu lực**: 28/07/2026
- **Trạng thái**: Approved | **Phân loại**: Internal Confidential
- **Lịch sử đổi mới chính**:
  * v1.0 (27/06/2026): Hoàn thiện 7 module nghiệp vụ gốc.
  * v1.3 (01/07/2026): Chuyển sang cơ chế sinh lộ trình tổng quan & sinh giáo án chi tiết theo buổi.
  * v1.6 (02/07/2026): Thêm Warm-up/Cool-down, xử lý bỏ tập, Onboarding tối giản (hỏi thiết bị/dị ứng theo ngữ cảnh), Module Admin và Tái cấu trúc quy trình 3.4 thành các Quy tắc nghiệp vụ BR-AC-04 -> BR-AC-08 (CR & Signals B1-B4), tổng quát hóa BR-WL-02.
  * v1.7 (03/07/2026): Bổ sung luồng tập phi AI (timer/nhạc/hướng dẫn) và tư vấn món ăn ngoài.
  * v1.18 (28/07/2026): Chuẩn hóa Lộ trình cố định 4 tuần, mô hình 4 tầng (Roadmap -> WeekPlan -> DayPlan -> SessionPlan), quy tắc thích ứng SCR & ΔRPE, Signal B1-B4, thích ứng sau chấn thương, và loại bỏ hoàn toàn fitness_level, Pause, Cancel.
  * v1.19 (19/11/2026): Tinh chỉnh ranh giới Bounded Context theo DDD: Chuyển 100% việc quản lý danh mục dị ứng thực phẩm (`user_allergies`) sang module Nutrition (`nutrition.user_allergies`); bổ sung API cá nhân CRUD dị ứng tại Nutrition; loại bỏ hoàn toàn tham số dị ứng thủ công ở các API gen bữa ăn, tự động truy vấn cục bộ trong schema Nutrition để tối ưu hiệu năng và độ tự trị tuyệt đối.
  * v1.20 (28/11/2026): Đơn giản hóa Signal B1/B2 thành đề xuất check-in (BR-AC-05, BR-AC-06): B1 chỉ tính 3 buổi lỡ liên tiếp và đề xuất giảm tải 7 ngày tới bằng code (không gọi AI); B2 tính theo slot và đề xuất dời/bỏ slot trong profile; mỗi người tối đa 1 đề xuất đang chờ, không có hạn: chỉ đóng khi user trả lời hoặc tự làm đề xuất hết cần thiết, không nhắc lại.

---

## 1. BỐI CẢNH & MỤC TIÊU NGHIỆP VỤ
- **Bối cảnh**: Nền tảng số hỗ trợ tập luyện + dinh dưỡng cá nhân hóa tự động bằng AI & Computer Vision, giúp giải quyết rào cản chi phí PT và duy trì động lực cho người mới tập.
- **Mục tiêu**:
  * **OB-01 (Chi phí)**: Giảm 90% chi phí hướng dẫn so với thuê PT truyền thống.
  * **OB-02 (An toàn)**: Giảm chấn thương nhờ phân tích góc khớp sửa lỗi tư thế thời gian thực.
  * **OB-03 (Duy trì)**: Tỷ lệ người dùng tiếp tục tập luyện sau 30 ngày đạt $\ge 40\%$.
  * **OB-04 (Tư thế)**: Chuẩn hóa tư thế cho người mới qua camera phản hồi tức thì.
  * **OB-05 (Dinh dưỡng)**: Cá nhân hóa sâu thực đơn theo thể trạng, ngân sách và mục tiêu.

---

## 2. PHÂN TÍCH TÁC NHÂN (STAKEHOLDERS)
- **ACT-01 (User)**: Người tập. Nhập chỉ số, check-in, tập dưới camera, theo dõi sức khỏe & ăn uống. (High)
- **ACT-02 (AI Coach)**: Hệ thống. Phân tích hiệu suất, sinh lộ trình/lịch tập, động viên, chỉnh giáo án. (High)
- **ACT-03 (AI Camera)**: Hệ thống. Xử lý video, tracking khớp (17 điểm), đếm rep, đo ROM, phát hiện lỗi tư thế. (High)
- **ACT-04 (AI Nutrition)**: Hệ thống. Tính calo/macro cá nhân hóa, gợi ý & luân chuyển thực đơn không trùng. (Medium)
- **ACT-05 (Admin)**: Quản trị viên. Quản lý thư viện bài tập, thực đơn, kiểm tra dữ liệu và bảo mật. (Low)

---

## 3. BẢN ĐỒ QUY TRÌNH NGHIỆP VỤ

### 3.1 Quy trình Khởi tạo (Onboarding & Planning)
1. User nhập thông tin cơ bản, chỉ số cơ thể, mục tiêu ( Tăng cơ/Giảm mỡ ), nhóm cơ ưu tiên & khung giờ rảnh, dụng cụ có sẵn.
2. User khai báo chấn thương cũ hoặc bệnh lý mãn tính.
3. khởi tạo Lộ trình 4 tuần (Accumulation, Overload, Peak, Deload) chi tiết (bài tập, set, rep, tạ gợi ý, thời gian nghỉ) tương ứng các thời gian rảnh và Gợi ý dinh dưỡng.

### 3.2 Quy trình Luyện tập (Workout Execution)
1. User check-in & cấu hình playlist âm nhạc (phát chạy ngầm xuyên suốt buổi tập).
2. **Khởi động (Warm-up)**.
3. **Thực hiện bài tập chính**: Cả hai nhánh AI và Phi AI đều được thiết kế đồng nhất (cùng có nhạc nền chạy ngầm, timer đếm ngược, tuỳ chọn xem/nghe hướng dẫn on-demand). Sự khác biệt duy nhất là việc kích hoạt module AI Camera:
   - **Đối với bài tập có hỗ trợ AI Camera (Nhánh AI)**: Bật camera trước/sau, căn chỉnh khoảng cách (1.5m - 2m) và ánh sáng. AI Camera tracking khung xương (17 điểm), ước lượng tạ thực tế, đếm rep, tính ROM %, chấm Form Score. Nếu sai tư thế: Audio Ducking (giảm nhạc nền) + Phát giọng nói sửa lỗi thời gian thực (độ trễ <500ms). User xác nhận kết quả set (hệ thống tự động điền rep, tạ, Form Score).
   - **Đối với bài tập phi AI (Nhánh tự ghi nhận)**: Tắt camera. User tự thực hiện theo nhịp của mình và tự nhập kết quả set thủ công khi hoàn thành (Form Score ghi nhận N/A).
4. **Dãn cơ (Cooldown)**.
5. Nghỉ ngơi → Lặp lại cho đến khi hoàn thành giáo án → Nhận Post-session Report sau khi kết thúc buổi tập.
6. Trong quá trình tập luyện nếu user có chấn thương thì lập tức dừng buổi tập.

### 3.3 Quy trình Đánh giá & Điều chỉnh Lộ trình (Adaptive Review Cycle)
1. **Trigger A (Cuối chu kỳ 4 tuần)**: AI Coach tính Tỷ lệ hoàn thành Set ($SCR = \frac{\text{Số Set thực tế}}{\text{Số Set giao}} \times 100\%$) và Độ lệch mệt mỏi ($\Delta RPE = RPE_{\text{Thực tế}} - RPE_{\text{Target}}$) để tự động điều chỉnh tạ và cấu hình lại lộ trình theo quy tắc **BR-AC-04**.
2. **Trigger B (Giữa chu kỳ - Event-driven)**: Hệ thống liên tục quét 4 tín hiệu hành vi độc lập (Không hoạt động, Lịch không tương thích, Tập quá tải, Tiến bộ đình trệ) hoặc khi User cập nhật hồ sơ (`ProfileUpdated`) để đề xuất **Re-generate các giáo án chưa tập (`scheduled_date >= today`)** trong 4 tuần theo các quy tắc **BR-AC-05** -> **BR-AC-08**.

---

## 4. YÊU CẦU CHỨC NĂNG CHI TIẾT (FR)

### Module 1: Quản lý Người dùng & Hồ sơ
| Mã | Nghiệp vụ chi tiết | MoSCoW |
|---|---|---|
| **FR-UM-01** | **Đăng ký/Đăng nhập**: Qua Email, SĐT (xác thực OTP) và liên kết MXH (Google, Apple, Facebook). | M |
| **FR-UM-02** | **Hồ sơ sức khỏe**: Khai báo tuổi, giới tính, chiều cao, cân nặng, mục tiêu, chấn thương/bệnh lý. | M |
| **FR-UM-03** | **Khung giờ cố định**: Bắt buộc chọn tối thiểu 1 khung giờ tập cố định trong ngày để nhắc lịch. | M |
| **FR-UM-04** | **Nhắc lịch tự động**: Push Notification trước 15 phút theo phong cách AI Coach đã chọn. | S |

### Module 2: AI Coach cá nhân
| Mã | Nghiệp vụ chi tiết | MoSCoW |
|---|---|---|
| **FR-AC-01** | **Khởi tạo kế hoạch**: Sinh Lộ trình 4 tuần (28 ngày tập) phân bổ nhóm cơ & RPE target theo 4 pha (Accumulation, Overload, Peak, Deload) và toàn bộ giáo án chi tiết dựa trên `available_slots`, `primary_goal`, `preferred_muscle_groups`, `available_equipment`. | M |
| **FR-AC-02** | **Tự động điều chỉnh**: Phân tích hiệu suất tập để tăng/giảm tạ | M |
| **FR-AC-03** | **Bài tập thay thế**: Loại bỏ bài tác động vào vùng chấn thương đột xuất cho đến khi báo phục hồi. | S |
| **FR-AC-04** | **Đồng hành**: Gửi tin nhắn động viên cá nhân hóa dựa trên dữ liệu thực tế (PR, quay lại sau nghỉ dài). | S |
| **FR-AC-05** | **Phong cách Coach**: Cho chọn nghiêm khắc, thân thiện, khoa học. | C |
| **FR-AC-06** | **Re-generate linh hoạt**: Khi có thay đổi hồ sơ hoặc sức khỏe ➔ Re-generate các giáo án chưa thực thi (`scheduled_date >= today`). | M |
| **FR-AC-07** | **Warm-up/Cool-down**: Tự chèn khởi động (5-10') và giãn cơ (5') theo nhóm cơ sẽ tập của giáo án cho phép user bỏ qua. | M |

### Module 3: AI Camera Coach (Phân tích tư thế)
| Mã | Nghiệp vụ chi tiết | MoSCoW |
|---|---|---|
| **FR-CC-01** | **Tracking khung xương**: Phân tích video xác định 17 điểm khớp chính trên cơ thể. | M |
| **FR-CC-02** | **Đo lường góc ROM**: Tính toán biên độ chuyển động (ROM) khớp & tỷ lệ hoàn thiện rep. | M |
| **FR-CC-03** | **Phát hiện lỗi**: So so sánh tọa độ khớp với mô hình chuẩn để phát hiện lỗi kỹ thuật (võng lưng, gối chụm...). | M |
| **FR-CC-04** | **Cảnh báo real-time**: Overlay hình ảnh & âm thanh hướng dẫn sửa lỗi tức thì với độ trễ <500ms. | M |
| **FR-CC-05** | **Chấm điểm Form**: Tính điểm Form Score (0-100) cho mỗi rep dựa trên ROM, căn chỉnh khớp, tốc độ. | S |

### Module 4: Quản lý Buổi tập (Workout Logging)
| Mã | Nghiệp vụ chi tiết | MoSCoW |
|---|---|---|
| **FR-WL-01** | **Ghi chép tự động**: Điền rep, % hoàn thiện và ước lượng tạ thực tế (qua kích thước đĩa tạ & tốc độ nâng). | M |
| **FR-WL-02** | **Ghi chép thủ công**: Cho phép sửa kết quả set. Hỗ trợ luồng tập phi AI tích hợp trình bấm giờ (timer), âm nhạc chạy ngầm và hướng dẫn xem/nghe trực quan tùy chọn. | M |
| **FR-WL-03** | **Tương tác âm thanh**: Audio Ducking tự giảm nhạc nền khi AI phát giọng nói cảnh báo tư thế. | S |
| **FR-WL-04** | **Ghi nhận PR**: Tính 1RM ước tính (Epley Formula) sau buổi và vinh danh ăn mừng nếu đạt PR mới. | S |

### Module 5: Dinh dưỡng AI
| Mã | Nghiệp vụ chi tiết | MoSCoW |
|---|---|---|
| **FR-NU-01** | **Tính kcal cá nhân**: Tính TDEE/macro hàng ngày theo công thức Mifflin-St Jeor & mức vận động thực tế. | M |
| **FR-NU-02** | **Đa lựa chọn**: Gợi ý bữa ăn linh hoạt (tự chuẩn bị, ăn ngoài) chia theo 3 mức giá; ưu tiên đề xuất sản phẩm/gói ăn sẵn có hoặc đối tác. | S |
| **FR-NU-03** | **Anti-Repetition**: Không lặp lại nguồn protein chính trong 7 ngày, tinh bột 5 ngày, chủ đề món 3 ngày. | M |
| **FR-NU-04** | **Nhật ký ăn uống**: Log bữa ăn thực tế bằng cách tìm kiếm món ăn hoặc quét mã vạch sản phẩm. | S |
| **FR-NU-05** | **Quản lý Dị ứng cá nhân**: Lưu trữ danh mục nguyên liệu/thực phẩm gây dị ứng hoặc kiêng cữ trong bảng riêng (`nutrition.user_allergies`). Cung cấp API cá nhân cho phép xem danh sách dị ứng của bản thân (`GET /api/v1/nutrition/allergies`) và đồng bộ/cập nhật toàn bộ danh sách (`PUT /api/v1/nutrition/allergies`) với cơ chế Differential Sync tối ưu I/O và chuẩn hóa UPPERCASE/trim. | M |
| **FR-NU-06** | **Tự động cách ly dị ứng cục bộ**: Loại bỏ các tham số dị ứng thủ công khỏi các API sinh thực đơn (`GetTodayMenu`, `RecalibratePlanWithPantry`). Khi kích hoạt sinh thực đơn (cả luồng Cron hàng loạt 5:00 AM và On-demand), hệ thống tự động truy vấn danh sách dị ứng trực tiếp từ DB của Nutrition, áp dụng bộ lọc an toàn trước và trong quá trình AI đề xuất (0 network call sang module khác). | M |

### Module 6: Theo dõi Tiến trình
| Mã | Nghiệp vụ chi tiết | MoSCoW |
|---|---|---|
| **FR-PT-01** | **Ghi nhận chỉ số**: Cập nhật cân nặng, % mỡ cơ thể, số đo các vòng cơ bắp & lưu ảnh tiến trình. | M |
| **FR-PT-02** | **Phân tích xu hướng**: Vẽ biểu đồ xu hướng biến động cân nặng, sức mạnh (1RM) và điểm Form trung bình. | S |
| **FR-PT-03** | **AI phân tích sâu**: Gửi báo cáo định kỳ đánh giá tiến trình kèm lời khuyên tối ưu hóa. | S |

### Module 7: Quản trị Hệ thống (Admin)
| Mã | Nghiệp vụ chi tiết | MoSCoW |
|---|---|---|
| **FR-SM-01** | **Thư viện bài tập**: CRUD bài tập (nhóm cơ, video hướng dẫn, tọa độ khớp chuẩn, dụng cụ, bài thay thế). Cần Admin duyệt mới kích hoạt. | M |
| **FR-SM-02** | **Thư viện dinh dưỡng**: CRUD thực phẩm (kcal, macro, phân loại chay/Halal, nhãn dị ứng). | M |
| **FR-SM-03** | **Dashboard giám sát**: Theo dõi tỉ lệ tracking thành công, độ trễ cảnh báo (<500ms), tỉ lệ lỗi hệ thống. | S |

---

## 5. QUY TẮC NGHIỆP VỤ (BUSINESS RULES - BR)

| Mã | Module | Nội dung quy tắc nghiệp vụ |
|---|---|---|
| **BR-UM-01** | Hồ sơ | Hồ sơ sức khỏe phải hoàn thiện **$\ge 80\%$** trước khi kích hoạt AI Coach và sinh lộ trình tập đầu tiên. |
| **BR-AC-01** | Tập luyện | Lịch tập tối đa **6 buổi/tuần** |
| **BR-AC-02** | Tiến độ | **Giới hạn**:<br>Mọi điều chỉnh mức tạ/tải trọng đều bị giới hạn tối đa trong khoảng **$\pm 30\%$** so với mức tạ cao nhất trong lịch sử hoặc mức tạ gợi ý gần nhất của bài tập đó. |
| **BR-CC-01** | AI Camera | Rep hợp lệ để đếm số khi biên độ chuyển động (ROM) khớp đạt ít nhất **$\ge 70\%$** so với biên độ tiêu chuẩn. |
| **BR-CC-02** | Chống gian lận | Tỷ lệ frame nhận diện khớp hợp lệ < 50% trong buổi tập dưới camera → Đánh dấu "Không đạt chuẩn xác thực" (Chỉ áp dụng khi sử dụng AI Camera, trừ bài nằm sàn/phòng tối được chuyển sang ghi nhận thủ công). |
| **BR-NU-01** | Dinh dưỡng | AI Nutrition tuyệt đối không gợi ý thực đơn tổng năng lượng dưới **1,200 kcal/ngày** cho bất kỳ đối tượng nào. |
| **BR-NU-02** | Dinh dưỡng | Nguồn protein chính đã ăn trong Meal History sẽ bị khóa không gợi ý lại trong vòng **7 ngày tiếp theo**. |
| **BR-AC-03** | Tập luyện | **Xử lý Bỏ tập**: Ngày tập trôi qua mà không thực hiện sẽ tự động chuyển sang trạng thái **`SKIPPED`** (tính 0 set hoàn thành vào $SCR$). Buổi bị dừng giữa chừng vì đau (`ABORTED`, lý do `pain`) không tính vào $SCR$ tuần, vì app đã hứa không tính vào tải của người tập. |
| **BR-AC-04** | Lộ trình | **Quy tắc Thích ứng & Điều chỉnh Định kỳ (Trigger A)**:<br>Chạy cuối mỗi tuần/chu kỳ dựa trên $SCR = \frac{\text{Số Set thực tế}}{\text{Số Set giao}} \times 100\%$ và $\Delta RPE = RPE_{\text{Thực tế}} - RPE_{\text{Target}}$:<br>1. **Tăng tải lũy tiến**: Khi $SCR \ge 80\%$ và $\Delta RPE \le -1.0$ (buổi tập nhẹ hơn kế hoạch rõ rệt; vùng $-1.0 < \Delta RPE < +2.0$ giữ nguyên lịch 4 tuần `NoOp`) $\rightarrow$ Tự động tăng tải cho các buổi còn lại bằng code (không gọi AI) theo **double progression**: bài có tạ tăng rep trong dải của số rep đã kê (kê ≤ 6 rep: dải 4–6, +1 rep/tuần; 7–12 rep: dải 8–12; ≥ 13 rep: dải 15–20; +2 rep/tuần); chạm đỉnh dải thì lên đúng một nấc tạ (tạ đơn/kettlebell 2 kg; tạ đòn/EZ/máy/cáp 2,5 kg) và rep về đáy dải. Không vượt +30% PR (BR-AC-02), không vượt 1,5× cân nặng khi chưa có PR, không vượt 300 kg (BR-AC-13); nếu không đọc được PR thì giữ tạ, chỉ tăng rep. Bài tự trọng +2 rep (tối đa 20), bài giữ +5 giây (tối đa 90). Không tăng: tuần DELOAD, buổi recovery, buổi đã Eased, bài đang bị giới hạn vì chấn thương.<br>2. **Quản lý mệt mỏi & Deload**: Khi 3 buổi trong tuần có $RPE_{\text{Thực tế}} \ge \min(RPE_{\text{Target cao nhất của buổi}} + 1,\ 10)$ hoặc $\Delta RPE \ge +2.0$ $\rightarrow$ Tự động kích hoạt Deload cho **tuần kế tiếp** bằng code (không gọi AI, tái sử dụng cơ chế easeSession của BR-AC-05): giảm 30% số set chính (tối thiểu 1 set/bài), giảm 10% tạ làm tròn xuống theo nấc tạ, RPE về đáy pha (không nâng RPE của bài đang giới hạn vì chấn thương), bỏ qua buổi đã Eased và tuần DELOAD.<br>3. **Chốt trần tải trước Guardrail**: Sau khi điều chỉnh (cả tăng tải, Deload lẫn Express), hệ thống quét toàn bộ buổi sắp tới (kể cả tuần DELOAD, buổi đã Eased, bài chấn thương) để hạ mọi mức tạ vượt +30% PR về nấc tạ gần nhất ≤ trần (fallback 0,5 kg khi không có nấc). Nếu không có buổi nào thay đổi thì vẫn đánh dấu đã review nhưng không phát `RoadmapAdjusted`.<br>4. **Thích ứng Lịch bận kéo dài**: Khi $SCR < 50\%$ trong 2 tuần liên tiếp $\rightarrow$ Gọi AI Coach rút gọn giáo án sang Express 30 phút. |
| **BR-AC-05** | Lộ trình | **Signal B1 (Bỏ tập liên tiếp)**: 3 buổi theo lịch gần nhất đã qua đều bị lỡ (`SKIPPED`, `ABORTED` không vì đau, hoặc `PENDING` đã qua ngày; buổi dừng vì đau không tính) $\rightarrow$ AI Coach gửi đề xuất check-in theo phong cách đã chọn: **"Lên lại lịch giúp tôi"** hoặc **"Giữ nguyên"**. Đồng ý thì hệ thống giảm tải ngay bằng code (không gọi AI, không đổi bài) các buổi training chưa tập trong 7 ngày tới, trừ tuần DELOAD và buổi recovery (vốn đã nhẹ): tổng set chính còn tối đa 70% (cắt từ bài nhiều set nhất, tối thiểu 1 set/bài), tạ −10% làm tròn xuống theo nấc tạ của dụng cụ (BR-AC-04), RPE mục tiêu về mức thấp nhất của pha. Lý do: sau một đợt nghỉ, sức bền và khả năng chịu tải giảm nhanh hơn sức mạnh; quay lại ngay với tải đầy đủ (nhất là tuần Overload/Peak) dễ đau cơ nặng, chấn thương, không hoàn thành set và nản bỏ tiếp. Mức giảm dùng lại đúng con số Deload của BR-AC-04. Các buổi đã lỡ giữ nguyên trạng thái; tăng tải lũy tiến không áp dụng cho buổi vừa giảm. Không tự chỉnh lịch nếu user chưa đồng ý. Chỉ đề xuất lại sau khi user đã hoàn thành ít nhất 1 buổi.<br>**Quy tắc chung của đề xuất check-in (B1, B2)**: mỗi user tối đa 1 đề xuất đang chờ (B1 ưu tiên hơn B2); đề xuất hiện thành thẻ trên Home kèm 1 push; đề xuất **không có hạn**: thẻ nằm trên Home tới khi user trả lời, không gửi nhắc; đóng thẻ được tính là "Giữ nguyên". Hệ thống tự rút lại đề xuất (`WITHDRAWN`, lịch giữ nguyên) khi user đã tự giải quyết trước khi trả lời: B1 khi user hoàn thành 1 buổi bất kỳ; B2 khi user tập đúng slot đó, tự sửa/xoá slot trong hồ sơ, hoặc khi xuất hiện chuỗi B1 (B1 thay thế B2 đang chờ). Cùng một chuỗi buổi lỡ chỉ được đề xuất một lần. |
| **BR-AC-06** | Lịch tập | **Signal B2 (Kẹt lịch cố định / Pattern Mismatch)**: 3 buổi theo lịch gần nhất của cùng một slot (thứ + giờ), mỗi buổi cách nhau đúng 7 ngày, đều bị lỡ (định nghĩa như BR-AC-05) $\rightarrow$ AI Coach đề xuất: **dời slot** sang thứ khác (giữ giờ, thứ đó chưa có slot trùng giờ), **bỏ hẳn slot** (khi còn ≥ 2 slot), hoặc **giữ nguyên**. Đồng ý thì cập nhật slot trong hồ sơ (lịch được xếp lại qua `ProfileUpdated`); từ chối thì giữ nguyên và không hỏi lại về slot đó. Bị rút lại không tính là từ chối: slot chỉ được đề xuất lại khi có thêm buổi lỡ mới ở slot đó. Không đề xuất B2 khi user đang trong chuỗi bỏ tập của BR-AC-05 (B2 dành cho người vẫn tập nhưng luôn lỡ một slot); slot được nhận diện theo thứ + giờ bắt đầu; nếu user tự đổi slot trong hồ sơ trước khi trả lời thì đề xuất tự đóng. Áp dụng quy tắc chung của đề xuất check-in (BR-AC-05). |
| **BR-AC-07** | Tập luyện | **Tập ngoài lịch (Ad-hoc Workout)**:<br>Thực hiện trực tiếp thông qua 2 tùy chọn trên ứng dụng:<br>1. **Tự chọn bài tập**: Chọn trực tiếp các bài tập từ danh mục.<br>2. **AI gợi ý giáo án**: Bấm nút "Tạo bài tập", nhập thông tin (nhóm cơ, thời lượng, cường độ) để gọi trực tiếp API `SuggestAdHocSession` (function tư vấn đồng bộ) khởi tạo giáo án JIT. |
| **BR-AC-08** | Lộ trình | **Signal B4 (Cơ bắp bị chai lỳ / Plateau)**:<br>Kích hoạt khi Sức mạnh ước tính (1RM) của bài tập chính không tăng trong 2 tuần liên tiếp (chỉ tính các tuần có $SCR \ge 80\%$). AI Coach gửi tin nhắn đề xuất các phương án phá Plateau:<br>• **Đổi biến thể bài tập tương đương** (VD: Barbell Bench Press $\rightarrow$ Dumbbell Press).<br>• **Điều chỉnh dải Rep/Set** (VD: Chuyển từ 8–10 reps sang 4–6 reps heavy).<br>• **Thay đổi thứ tự bài tập** trong buổi tập. |
| **BR-AC-09** | Tập luyện | **Thích ứng sau phục hồi (Post-Injury Adaptation)**: Khi một khớp chấn thương được xác nhận phục hồi (`recovered`), hệ thống áp dụng cơ chế bảo vệ trong **3 buổi tập đầu tiên** liên quan đến nhóm cơ của khớp đó: (1) Giới hạn tải lượng gợi ý tối đa không vượt quá **50%** mức tạ cao nhất lịch sử (PR) trước chấn thương. (2) Ưu tiên gợi ý các bài tập dùng Bodyweight hoặc Machine/Cable (đường chuyển động cố định) thay vì bài Free Weight tự do. (3) Chỉ cho phép quay lại Progressive Overload bình thường khi đạt RPE $\le 7$ (với bài tập dùng AI Camera bổ sung thêm điều kiện Form Score $\ge 80\%$; với bài tập Phi AI chỉ cần RPE $\le 7$) liên tục trong 3 buổi tập bảo vệ này. |
| **BR-WL-01** | Buổi tập | **Giới hạn thời gian**: Cảnh báo kết thúc sau 90 phút (người mới) hoặc 180 phút (người cũ). Đạt 240 phút không tương tác → Tự động đóng buổi tập, lưu nhãn `Anomalous Session`, loại dữ liệu khỏi tính Overload, buổi sau bắt buộc Recovery. |
| **BR-WL-02** | Buổi tập | **Phát hiện tải lượng luyện tập (Training Load) bất thường**: Tải lượng buổi tập > 250% trung bình 5 buổi gần nhất có cùng nhóm cơ/mục tiêu → Yêu cầu xác nhận trước khi lưu; bắt buộc chèn $\ge 1$ ngày nghỉ hoàn toàn cho nhóm cơ đó. |
| **BR-WL-03** | Buổi tập | **Ghi nhận bài tập phi AI**: Đảm bảo tính liên tục của dữ liệu hiệu suất tổng thể. Các bài tập phi AI không ghi nhận điểm Form Score (báo N/A/Trống), chỉ ghi nhận số set, rep/thời gian thực tế và mức tạ (do người dùng tự nhập) để làm cơ sở tính Tải lượng tập luyện (Training Load) và Overload. |
| **BR-NU-03** | Dinh dưỡng | **Tư vấn Dinh dưỡng**: AI Coach hỗ trợ tư vấn chi tiết định lượng cho đồ ăn tự chuẩn bị hoặc quán ngoài tiệm, nhưng luôn kèm đề xuất sản phẩm đối tác tiện lợi tương đương nếu có. |
| **BR-NU-04** | Dinh dưỡng | **Cách ly Dị ứng Cục bộ**: AI Nutrition bắt buộc phải loại bỏ 100%  danh sách dị ứng của người dùng. Danh sách dị ứng được quản lý và truy vấn trực tiếp trong module Nutrition (`nutrition.user_allergies`); loại bỏ hoàn toàn việc bắt Client truyền thủ công tham số dị ứng khi gọi các API sinh thực đơn. |

---

## 6. YÊU CẦU DỮ LIỆU NGHIỆP VỤ (DATA)
- **Đầu vào (Inputs)**:
  * Profile: Chỉ số cơ thể, mục tiêu, chấn thương/bệnh lý, khung giờ cố định, danh sách dụng cụ khả dụng (`available_equipment`).
  * Dinh dưỡng: Danh mục nguyên liệu dị ứng/kiêng cữ (`nutrition.user_allergies`), Nhật ký ăn uống (Meal Logs).
  * Video: Luồng video $\ge 720\text{p}$, $30\text{fps}$.
  * RPE: Đánh giá gắng sức (1-10) sau set/buổi.
  * Nhật ký ăn uống (Meal Logs).
- **Đầu ra (Outputs)**:
  * Lộ trình 4 tuần & Lịch tập tuần (phân bổ cơ).
  * Giáo án buổi: Bài tập, set, rep, tạ gợi ý, video demo.
  * Thực đơn ngày: 3 bữa chính + 1 bữa phụ (3 mức giá, chi tiết macro/calo).
  * Cảnh báo sửa tư thế (Visual Overlay + Audio Alert).
  * Báo cáo buổi tập: Tổng time, volume, calo, Form trung bình, lỗi phổ biến, lời khuyên phục hồi.

---

## 7. GIẢ ĐỊNH & RÀNG BUỘC (CONSTRAINTS)
- **Assumption-01**: Khoảng cách tập cách camera 1.5m - 2m, đủ sáng.
- **Assumption-02**: Thiết bị tối thiểu iOS 14 / Android 8.0, camera hoạt động bình thường.
- **Assumption-03 (Thu thập thông tin dần)**: Thông tin không bắt buộc trong Onboarding được hỏi dần qua hội thoại ngữ cảnh. Hệ thống luôn có phương án dự phòng (bài không dụng cụ, thực đơn phổ thông) khi thiếu dữ liệu.
- **Constraint-01 (Y tế)**: Không đưa ra lời khuyên hoặc chẩn đoán y khoa.
- **Constraint-02 (Bảo mật)**: Xử lý video on-device (Edge AI); chỉ gửi tọa độ khớp dạng số về server.

---
*Tài liệu Đặc tả Yêu cầu Nghiệp vụ Cốt lõi theo chuẩn BABOK v3.0 – Cập nhật lần cuối ngày 02/07/2026*
