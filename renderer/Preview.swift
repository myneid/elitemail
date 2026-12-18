import AppKit
import WebKit

let app = NSApplication.shared
app.setActivationPolicy(.prohibited)
var width: CGFloat = 0
var height: CGFloat = 0
var page = 0
let config = WKWebViewConfiguration()
config.websiteDataStore = .nonPersistent()
config.defaultWebpagePreferences.allowsContentJavaScript = false
let web = WKWebView(frame: CGRect(x: 0, y: 0, width: width, height: height), configuration: config)
class Delegate: NSObject, WKNavigationDelegate {
  func webView(_ view: WKWebView, didFinish navigation: WKNavigation!) {
    view.evaluateJavaScript(
      "Math.max(document.body.scrollHeight,document.documentElement.scrollHeight)"
    ) { value, error in
      let total = CGFloat((value as? NSNumber)?.doubleValue ?? Double(height))
      let span = max(height, 1800)
      let last = max(0, Int(ceil(total / span)) - 1)
      let index = min(last, page)
      let shot = WKSnapshotConfiguration()
      view.setFrameSize(NSSize(width: width, height: min(16000, max(height, total))))
      let origin = CGFloat(index) * span
      let rows = max(height, ceil(min(span, total - origin) / 18) * 18)
      shot.rect = CGRect(x: 0, y: origin, width: width, height: rows)
      shot.snapshotWidth = NSNumber(value: Double(width / 2))
      let js = """
        Array.from(document.querySelectorAll('a[data-link]')).slice(0,500).map(a=>[
          Number(a.dataset.link), (a.innerText||a.querySelector('img')?.alt||'').trim().slice(0,120),
          Array.from(a.getClientRects()).concat(Array.from(a.querySelectorAll('img'),i=>i.getBoundingClientRect())).slice(0,64).map(r=>[r.left,r.top,r.right,r.bottom])
        ])
        """
      view.evaluateJavaScript(js) { boxes, _ in
        let header: [Any] = [index, last, Double(shot.rect.origin.y), Int(rows / 18), boxes ?? []]
        view.takeSnapshot(with: shot) { image, error in
          guard let tiff = image?.tiffRepresentation,
            let png = NSBitmapImageRep(data: tiff)?.representation(using: .png, properties: [:]),
            let response = try? JSONSerialization.data(withJSONObject: [
              header, png.base64EncodedString(),
            ])
          else { exit(2) }
          FileHandle.standardOutput.write(response + Data([10]))
          DispatchQueue.main.async { nextFrame() }
        }
      }
    }
  }
}
let delegate = Delegate()
web.navigationDelegate = delegate

// Only one document is in flight. Reset the viewport before measuring each one.
func nextFrame() {
  DispatchQueue.global().async {
    guard let line = readLine() else { exit(0) }
    DispatchQueue.main.async { loadFrame(line) }
  }
}
func loadFrame(_ line: String) {
  guard let request = try? JSONSerialization.jsonObject(with: Data(line.utf8)) as? [Any],
    request.count == 4, let html = request[0] as? String,
    let w = request[1] as? Int, let h = request[2] as? Int,
    let index = request[3] as? Int
  else { exit(4) }
  width = CGFloat(w)
  height = CGFloat(h)
  page = index
  web.setFrameSize(NSSize(width: width, height: height))
  web.loadHTMLString(html, baseURL: nil)
}
DispatchQueue.main.async { nextFrame() }
app.run()
