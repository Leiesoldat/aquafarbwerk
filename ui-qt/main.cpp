// aquapx-settings-qt: a standalone Qt6 window for aquapx's settings, a tab per device (D5 Next:
// pump ring and RGBpx LED; LEAKSHIELD; Farbwerk: RGB outputs 1-4), each output a lighting
// panel (lighting.h): mode and colours, the mode's range with its live reading, and for the
// Farbwerk strip type and fading.
// It talks to the plugin over its settings socket (/run/aquapx-ui.sock; see
// internal/service/uisock.go): one JSON object per line each way.

#include "lighting.h"

#include <QApplication>
#include <QTabWidget>
#include <QCheckBox>
#include <QDoubleSpinBox>
#include <QFile>
#include <QGridLayout>
#include <QGroupBox>
#include <QHBoxLayout>
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QLabel>
#include <QLinearGradient>
#include <QLocalSocket>
#include <QPainter>
#include <QPainterPath>
#include <QPushButton>
#include <QScrollArea>
#include <QTimer>
#include <QVBoxLayout>
#include <QWidget>

#include <algorithm>
#include <cmath>
#include <optional>
#include <vector>

// ---------------------------------------------------------------------------------------------
// Settings socket

static QString socketPath()
{
    const QString env = qEnvironmentVariable("AQUAPX_UI_SOCKET");
    if (!env.isEmpty())
        return env;
    // The host path, then the host path as a distrobox container sees it.
    for (const QString &p : {QStringLiteral("/run/aquapx-ui.sock"),
                             QStringLiteral("/run/host/run/aquapx-ui.sock")}) {
        if (QFile::exists(p))
            return p;
    }
    return QStringLiteral("/run/aquapx-ui.sock");
}

// call sends one request and returns the response, or an error message in *err.
static std::optional<QJsonObject> call(const QJsonObject &req, QString *err)
{
    QLocalSocket s;
    s.connectToServer(socketPath());
    if (!s.waitForConnected(2000)) {
        *err = QStringLiteral("Can't reach the aquapx plugin (%1). Is CoolerControl running with "
                              "aquapx installed?")
                   .arg(s.errorString());
        return std::nullopt;
    }
    s.write(QJsonDocument(req).toJson(QJsonDocument::Compact) + '\n');
    if (!s.waitForBytesWritten(2000)) {
        *err = s.errorString();
        return std::nullopt;
    }
    while (!s.canReadLine()) {
        if (!s.waitForReadyRead(5000)) {
            *err = QStringLiteral("No answer from the aquapx plugin");
            return std::nullopt;
        }
    }
    QJsonParseError pe;
    const QJsonDocument doc = QJsonDocument::fromJson(s.readLine(), &pe);
    if (pe.error != QJsonParseError::NoError || !doc.isObject()) {
        *err = QStringLiteral("Bad answer from the aquapx plugin");
        return std::nullopt;
    }
    const QJsonObject resp = doc.object();
    if (!resp.value(QStringLiteral("ok")).toBool()) {
        *err = resp.value(QStringLiteral("error")).toString(QStringLiteral("Request failed"));
        return std::nullopt;
    }
    return resp;
}

// ---------------------------------------------------------------------------------------------
// Window

class Window : public QWidget
{
public:
    Window()
    {
        setWindowTitle(QStringLiteral("aquapx settings"));
        resize(1060, 760);

        struct Spec {
            const char *key, *label;
        };
        const std::vector<Spec> specs = {
            {"d5pump", "D5 Next pump ring"}, {"d5rgbpx", "D5 Next RGBpx LED"}, {"leakshield", "LEAKSHIELD"},
            {"fw1", "Farbwerk RGB Output 1"}, {"fw2", "Farbwerk RGB Output 2"},
            {"fw3", "Farbwerk RGB Output 3"}, {"fw4", "Farbwerk RGB Output 4"},
        };
        const QString d5Note = QStringLiteral("The D5 Next's overall brightness (pump ring and RGBpx LEDs together) is "
                                              "CoolerControl's \"D5 Next Brightness\" channel.");
        for (const Spec &s : specs) {
            std::vector<std::pair<QString, QString>> others;
            for (const Spec &o : specs)
                if (QLatin1String(o.key) != QLatin1String(s.key))
                    others.emplace_back(QString::fromLatin1(o.key), QString::fromLatin1(o.label));
            const QString key = QString::fromLatin1(s.key);
            auto *p = new LightingPanel(key, others, key.startsWith(QLatin1String("d5")) ? d5Note : QString());
            p->onChanged = [this] { status(QStringLiteral("Unsaved changes")); };
            p->onCopyFrom = [this, p](const QString &from) {
                for (LightingPanel *o : panels_)
                    if (o->key() == from)
                        p->copyFrom(*o);
            };
            panels_.push_back(p);
        }

        auto scrolled = [](QWidget *w) {
            auto *s = new QScrollArea;
            s->setWidgetResizable(true);
            s->setFrameShape(QFrame::NoFrame);
            s->setWidget(w);
            return s;
        };
        auto *d5 = new QTabWidget;
        d5->addTab(scrolled(panels_[0]), QStringLiteral("Pump ring"));
        d5->addTab(scrolled(panels_[1]), QStringLiteral("RGBpx LED"));
        auto *fw = new QTabWidget;
        for (int n = 1; n <= 4; n++)
            fw->addTab(scrolled(panels_[2 + n]), QStringLiteral("RGB Output %1").arg(n));
        auto *tabs = new QTabWidget;
        tabs->addTab(d5, QStringLiteral("D5 Next"));
        tabs->addTab(scrolled(panels_[2]), QStringLiteral("LEAKSHIELD"));
        tabs->addTab(fw, QStringLiteral("Farbwerk"));

        auto *save = new QPushButton(QStringLiteral("Save"));
        save->setDefault(true);
        auto *reload = new QPushButton(QStringLiteral("Reload"));
        status_ = new QLabel;
        status_->setWordWrap(true);
        auto *bar = new QHBoxLayout;
        bar->addWidget(save);
        bar->addWidget(reload);
        bar->addWidget(status_, 1);

        auto *outer = new QVBoxLayout(this);
        outer->addWidget(tabs, 1);
        outer->addLayout(bar);

        connect(save, &QPushButton::clicked, this, [this] { saveSettings(); });
        connect(reload, &QPushButton::clicked, this, [this] { load(); });

        // Keep the readings live without touching what's being edited.
        auto *timer = new QTimer(this);
        connect(timer, &QTimer::timeout, this, [this] { refreshReadings(); });
        timer->start(2000);

        load();
    }

private:
    void status(const QString &text, bool error = false)
    {
        status_->setText(text);
        QPalette p = status_->palette();
        p.setColor(QPalette::WindowText, error ? QColor(0xd9, 0x4b, 0x4b) : palette().color(QPalette::WindowText));
        status_->setPalette(p);
    }

    void setOutputs(const QJsonArray &outputs)
    {
        for (const QJsonValue &ov : outputs) {
            const QJsonObject o = ov.toObject();
            const QString key = o.value(QStringLiteral("key")).toString();
            std::vector<ModeInfo> modes;
            for (const QJsonValue &mv : o.value(QStringLiteral("modes")).toArray()) {
                const QJsonObject m = mv.toObject();
                modes.push_back({m.value(QStringLiteral("name")).toString(), m.value(QStringLiteral("label")).toString(),
                                 m.value(QStringLiteral("min")).toInt(), m.value(QStringLiteral("max")).toInt(),
                                 m.value(QStringLiteral("kind")).toString(), m.value(QStringLiteral("source")).toString()});
            }
            for (LightingPanel *p : panels_)
                if (p->key() == key)
                    p->setModes(modes);
        }
    }

    void load()
    {
        QString err;
        const auto resp = call(QJsonObject{{QStringLiteral("op"), QStringLiteral("get")}}, &err);
        if (!resp) {
            status(err, true);
            return;
        }
        settings_ = resp->value(QStringLiteral("settings")).toObject();
        const QJsonObject readings = resp->value(QStringLiteral("readings")).toObject();
        setOutputs(resp->value(QStringLiteral("outputs")).toArray());
        for (LightingPanel *p : panels_) {
            p->setReadings(readings);
            p->load(settings_);
        }
        status(QStringLiteral("Loaded."));
    }

    void refreshReadings()
    {
        QString err;
        const auto resp = call(QJsonObject{{QStringLiteral("op"), QStringLiteral("get")}}, &err);
        if (!resp)
            return; // the next Save or Reload reports it
        const QJsonObject readings = resp->value(QStringLiteral("readings")).toObject();
        for (LightingPanel *p : panels_)
            p->setReadings(readings);
    }

    void saveSettings()
    {
        QJsonObject out = settings_;
        out.remove(QStringLiteral("open_window"));
        QStringList bad;
        for (const LightingPanel *p : panels_)
            p->collect(out, bad);
        if (!bad.isEmpty()) {
            status(QStringLiteral("Not saved: %1").arg(bad.join(QStringLiteral("; "))), true);
            return;
        }
        QString err;
        const QJsonObject req{{QStringLiteral("op"), QStringLiteral("set")}, {QStringLiteral("settings"), out}};
        if (!call(req, &err)) {
            status(err, true);
            return;
        }
        load();
        status(QStringLiteral("Saved. The plugin applies it within a few seconds."));
    }

    std::vector<LightingPanel *> panels_;
    QJsonObject settings_;
    QLabel *status_ = nullptr;
};

int main(int argc, char **argv)
{
    QApplication app(argc, argv);
    QApplication::setApplicationName(QStringLiteral("aquapx-settings-qt"));
    QApplication::setDesktopFileName(QStringLiteral("aquapx-settings-qt"));
    Window w;
    w.show();
    return app.exec();
}
