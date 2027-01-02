import AVFoundation
import UIKit

/// 扫码。扫到 kkbots 的二维码就关掉自己。
final class Scanner: UIViewController, AVCaptureMetadataOutputObjectsDelegate {
    var found: ((String) -> Void)?
    private let session = AVCaptureSession()
    private var preview: AVCaptureVideoPreviewLayer?
    private let tip = UILabel()

    override func viewDidLoad() {
        super.viewDidLoad()
        view.backgroundColor = .black
        tip.text = "对准电脑上的二维码"
        tip.textColor = .white
        tip.font = .preferredFont(forTextStyle: .body)
        tip.numberOfLines = 0
        tip.textAlignment = .center
        tip.translatesAutoresizingMaskIntoConstraints = false
        let close = UIButton(type: .system, primaryAction: UIAction(title: "取消") { [weak self] _ in self?.dismiss(animated: true) })
        close.tintColor = .white
        close.translatesAutoresizingMaskIntoConstraints = false
        view.addSubview(tip)
        view.addSubview(close)
        NSLayoutConstraint.activate([
            tip.centerXAnchor.constraint(equalTo: view.centerXAnchor),
            tip.widthAnchor.constraint(lessThanOrEqualTo: view.widthAnchor, constant: -48),
            tip.bottomAnchor.constraint(equalTo: close.topAnchor, constant: -24),
            close.centerXAnchor.constraint(equalTo: view.centerXAnchor),
            close.bottomAnchor.constraint(equalTo: view.safeAreaLayoutGuide.bottomAnchor, constant: -24),
        ])
        AVCaptureDevice.requestAccess(for: .video) { ok in
            DispatchQueue.main.async { ok ? self.start() : (self.tip.text = "没有相机权限。到系统设置里给 kkbots 打开，或者返回用「粘贴链接」") }
        }
    }

    private func start() {
        guard let cam = AVCaptureDevice.default(for: .video), let input = try? AVCaptureDeviceInput(device: cam), session.canAddInput(input) else {
            tip.text = "这台设备没有能用的相机，返回用「粘贴链接」"
            return
        }
        session.addInput(input)
        let out = AVCaptureMetadataOutput()
        session.addOutput(out)
        out.setMetadataObjectsDelegate(self, queue: .main)
        out.metadataObjectTypes = [.qr]
        let p = AVCaptureVideoPreviewLayer(session: session)
        p.videoGravity = .resizeAspectFill
        p.frame = view.bounds
        view.layer.insertSublayer(p, at: 0)
        preview = p
        DispatchQueue.global().async { self.session.startRunning() }
    }

    override func viewDidLayoutSubviews() {
        super.viewDidLayoutSubviews()
        preview?.frame = view.bounds
    }

    override func viewWillDisappear(_ animated: Bool) {
        super.viewWillDisappear(animated)
        DispatchQueue.global().async { self.session.stopRunning() }
    }

    func metadataOutput(_: AVCaptureMetadataOutput, didOutput list: [AVMetadataObject], from _: AVCaptureConnection) {
        guard let s = (list.first as? AVMetadataMachineReadableCodeObject)?.stringValue, s.hasPrefix("kkbots://"), let f = found else { return }
        found = nil
        UINotificationFeedbackGenerator().notificationOccurred(.success)
        dismiss(animated: true) { f(s) }
    }
}
