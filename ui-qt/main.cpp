// aquapx-settings-qt: a standalone Qt6 window for aquapx's settings, a tab per device (D5 Next:
// pump ring and RGBpx LED; LEAKSHIELD; Farbwerk: RGB outputs 1-4), each output a lighting
// panel (lighting.h): mode and colors, the mode's range with its live reading, and for the
// Farbwerk strip type and fading.
// It talks to the plugin over its settings socket (/run/aquapx-ui.sock; see
// internal/service/uisock.go): one JSON object per line each way.

#include "lighting.h"
#include "softsensors.h"

#include <QApplication>
#include <QTabWidget>
#include <QCheckBox>
#include <QCloseEvent>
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
#include <QMenu>
#include <QMessageBox>
#include <QPainter>
#include <QPainterPath>
#include <QPushButton>
#include <QScrollArea>
#include <QTime>
#include <QTimer>
#include <QToolButton>
#include <QVBoxLayout>
#include <QWidget>

#include <algorithm>
#include "themes.h"

#include <QIcon>
#include <QFileInfo>
#include <QDir>
#include <QStandardPaths>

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

// App IDs: a local build is aquapx-settings-qt (its .desktop entry and icon installed with
// cmake --install … --component desktop); an AppImage is aquapx-settings-appimage. KDE takes a
// Wayland window's title bar icon from the .desktop file named after its app ID, so with
// separate IDs a local build and an AppImage never share (or overwrite) an entry, and switching
// between them needs no cleanup.
inline const QString kLocalAppId = QStringLiteral("aquapx-settings-qt");
inline const QString kAppImageAppId = QStringLiteral("aquapx-settings-appimage");

// writeIfChanged writes data to path (making its folder) unless the file already holds it.
inline void writeIfChanged(const QString &path, const QByteArray &data)
{
    QFile f(path);
    if (f.open(QIODevice::ReadOnly)) {
        const bool same = f.readAll() == data;
        f.close();
        if (same)
            return;
    }
    QDir().mkpath(QFileInfo(path).path());
    f.setPermissions(QFileDevice::ReadOwner | QFileDevice::WriteOwner | QFileDevice::ReadGroup |
                     QFileDevice::ReadOther);
    if (f.open(QIODevice::WriteOnly | QIODevice::Truncate))
        f.write(data);
}

// registerAppImageDesktopEntry gives an AppImage the desktop entry for its app ID
// (aquapx-settings-appimage.desktop): Gear Lever names its own entry differently, so without
// this the title bar had no icon. The entry is hidden from menus (NoDisplay; Gear Lever's is
// the visible one) and points at this AppImage; rewritten only when it changes. It also
// removes the hidden aquapx-settings-qt entry an earlier AppImage (before the separate IDs)
// wrote, which would otherwise give a local build the AppImage's entry.
inline void registerAppImageDesktopEntry()
{
    const QString appImage = qEnvironmentVariable("APPIMAGE");
    if (appImage.isEmpty())
        return;
    const QString data = QStandardPaths::writableLocation(QStandardPaths::GenericDataLocation);
    const QString icons = data + QStringLiteral("/icons/hicolor/256x256/apps/");
    const QString apps = data + QStringLiteral("/applications/");

    const QString oldEntry = apps + kLocalAppId + QStringLiteral(".desktop");
    QFile old(oldEntry);
    if (old.open(QIODevice::ReadOnly)) {
        const QByteArray cur = old.readAll();
        old.close();
        if (cur.contains("NoDisplay=true") && cur.contains("aquapx-settings-qt-appimage.png"))
            QFile::remove(oldEntry);
    }
    QFile::remove(icons + QStringLiteral("aquapx-settings-qt-appimage.png"));

    const QString iconPath = icons + kAppImageAppId + QStringLiteral(".png");
    QFile res(QStringLiteral(":/icons/aquapx-settings-256.png"));
    if (res.open(QIODevice::ReadOnly))
        writeIfChanged(iconPath, res.readAll());
    const QString entry = QStringLiteral("[Desktop Entry]\nType=Application\nName=Aquapx Settings\n"
                                         "Exec=\"%1\"\nIcon=%2\nStartupWMClass=%3\nNoDisplay=true\n"
                                         "Terminal=false\n")
                              .arg(appImage, iconPath, kAppImageAppId);
    writeIfChanged(apps + kAppImageAppId + QStringLiteral(".desktop"), entry.toUtf8());
}

// themes is the window's ThemeManager (made once the application exists).
inline ThemeManager &themes()
{
    static ThemeManager m;
    return m;
}

class Window : public QWidget
{
public:
    Window()
    {
        setWindowTitle(QStringLiteral("Aquapx Settings"));
        resize(1060, 760);

        struct Spec {
            const char *key, *label;
        };
        const std::vector<Spec> specs = {
            {"d5pump", "D5 Next pump ring"}, {"d5rgbpx", "D5 Next RGBpx LED"}, {"leakshield", "LEAKSHIELD"},
            {"fw1", "Farbwerk RGB Output 1"}, {"fw2", "Farbwerk RGB Output 2"},
            {"fw3", "Farbwerk RGB Output 3"}, {"fw4", "Farbwerk RGB Output 4"},
        };
        // Copy settings only between outputs of the same device ("fw1".."fw4"; the D5 Next's
        // pump ring and RGBpx LED), like aquasuite.
        auto device = [](const char *key) { return QString::fromLatin1(key).left(2); };
        for (const Spec &s : specs) {
            std::vector<std::pair<QString, QString>> others;
            for (const Spec &o : specs)
                if (QLatin1String(o.key) != QLatin1String(s.key) && device(o.key) == device(s.key))
                    others.emplace_back(QString::fromLatin1(o.key), QString::fromLatin1(o.label));
            const QString key = QString::fromLatin1(s.key);
            auto *p = new LightingPanel(key, others, QString());
            p->onChanged = [this] { scheduleSave(); };
            p->onStripBar = [this, p] {
                for (LightingPanel *o : panels_)
                    if (o != p && o->hasStripBar())
                        o->mirrorStripBar(*p);
            };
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
        // Software sensors: what the plugin feeds each (aquasuite fills them on Windows).
        auto *d5Soft = new SoftSensorPanel(
            QStringLiteral("d5next"), 8, QStringList(8, QString()),
            QStringLiteral("The plugin sends these to the D5 Next once a second. Effects on the pump ring and the RGBpx LED "
                           "can follow them as Soft. Sensor 1\u20138 under Select data source. The D5 Next keeps a value "
                           "about 15 seconds, so a sensor goes back to unset when its source has no reading or the plugin "
                           "stops."));
        auto *fwSoft = new SoftSensorPanel(
            QStringLiteral("farbwerk"), 4,
            QStringList{QStringLiteral("cputemp"), QStringLiteral("gputemp"), QString(), QString()},
            QStringLiteral("The plugin sends these to the Farbwerk once a second; its Software Sensor 1\u20134 modes "
                           "follow them. While an output is in System Load, software sensor 3 carries the load instead."));
        softPanels_ = {d5Soft, fwSoft};
        for (SoftSensorPanel *sp : softPanels_)
            sp->onChanged = [this] { scheduleSave(); };
        auto *d5 = new QTabWidget;
        d5->addTab(scrolled(panels_[0]), QStringLiteral("Pump ring"));
        d5->addTab(scrolled(panels_[1]), QStringLiteral("RGBpx LED"));
        d5->addTab(scrolled(d5Soft), QStringLiteral("Software sensors"));
        auto *fw = new QTabWidget;
        for (int n = 1; n <= 4; n++)
            fw->addTab(scrolled(panels_[2 + n]), QStringLiteral("RGB Output %1").arg(n));
        fw->addTab(scrolled(fwSoft), QStringLiteral("Software sensors"));
        auto *tabs = new QTabWidget;
        tabs->addTab(d5, QStringLiteral("D5 Next"));
        tabs->addTab(scrolled(panels_[2]), QStringLiteral("LEAKSHIELD"));
        tabs->addTab(fw, QStringLiteral("Farbwerk"));

        // Like aquasuite, changes apply on their own a couple of seconds after the last edit.
        saveTimer_ = new QTimer(this);
        saveTimer_->setSingleShot(true);
        saveTimer_->setInterval(kApplyDelayMs);
        connect(saveTimer_, &QTimer::timeout, this, [this] { saveSettings(); });

        auto *reload = new QPushButton(QStringLiteral("Reload"));
        reload->setToolTip(QStringLiteral("Read the settings from the plugin again (changes not applied yet are dropped)"));
        status_ = new QLabel;
        status_->setWordWrap(true);
        // USB reset (like `usbreset`), for a device that stops responding: red, so it reads as
        // something to reach for when things are stuck, not an everyday setting.
        resetUSB_ = new QToolButton;
        resetUSB_->setText(QStringLiteral("\u21bb Reset USB\u2026"));
        resetUSB_->setToolTip(QStringLiteral("Reset a device's USB connection when it stops responding "
                                             "(the same as running usbreset)"));
        resetUSB_->setPopupMode(QToolButton::InstantPopup);
        resetUSB_->setMenu(new QMenu(resetUSB_));
        resetUSB_->setStyleSheet(QStringLiteral(
            "QToolButton { background: #b83a32; color: white; border: 1px solid #8e2a24; border-radius: 4px;"
            " padding: 4px 10px; font-weight: 600; }"
            "QToolButton:hover { background: #cc4339; }"
            "QToolButton:disabled { background: #6b4a47; color: #d8c8c6; }"
            "QToolButton::menu-indicator { image: none; }"));
        // Color theme: the system's look, or one of a few popular palettes (kept between runs).
        auto *theme = new QComboBox;
        theme->addItem(QStringLiteral("System"), QStringLiteral("system"));
        for (const ColorTheme &t : colorThemes())
            theme->addItem(t.name, t.id);
        theme->setCurrentIndex(std::max(0, theme->findData(ThemeManager::saved())));
        theme->setToolTip(QStringLiteral("Color theme of this window"));
        connect(theme, &QComboBox::currentIndexChanged, this,
                [theme] { themes().apply(theme->currentData().toString()); });
        auto *bar = new QHBoxLayout;
        bar->addWidget(status_, 1);
        bar->addWidget(new QLabel(QStringLiteral("Theme")));
        bar->addWidget(theme);
        bar->addSpacing(8);
        bar->addWidget(resetUSB_);
        bar->addSpacing(8);
        bar->addWidget(reload);

        auto *outer = new QVBoxLayout(this);
        outer->addWidget(tabs, 1);
        outer->addLayout(bar);

        connect(reload, &QPushButton::clicked, this, [this] {
            saveTimer_->stop();
            load();
        });

        // Keep the readings live without touching what's being edited.
        auto *timer = new QTimer(this);
        connect(timer, &QTimer::timeout, this, [this] { refreshReadings(); });
        timer->start(2000);

        load();
    }

private:
    static constexpr int kApplyDelayMs = 2000;

    void scheduleSave()
    {
        status(QStringLiteral("Applying in a moment…"));
        saveTimer_->start(); // restarts: applies once edits pause
    }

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
            // An effect's settings ("effect" of a mode: aqua.EffectDef).
            auto parseFx = [](const QJsonObject &e) {
                FxDef fx;
                for (const QJsonValue &cv : e.value(QStringLiteral("colors")).toArray()) {
                    const QJsonObject c = cv.toObject();
                    fx.colors.push_back({c.value(QStringLiteral("key")).toString(), c.value(QStringLiteral("label")).toString(),
                                          c.value(QStringLiteral("default")).toString()});
                }
                for (const QJsonValue &sv : e.value(QStringLiteral("settings")).toArray()) {
                    const QJsonObject st = sv.toObject();
                    fx.settings.push_back({st.value(QStringLiteral("key")).toString(), st.value(QStringLiteral("label")).toString(),
                                           st.value(QStringLiteral("min")).toInt(), st.value(QStringLiteral("max")).toInt(100),
                                           st.value(QStringLiteral("default")).toInt()});
                }
                for (const QJsonValue &wv : e.value(QStringLiteral("switches")).toArray()) {
                    const QJsonObject w = wv.toObject();
                    fx.switches.push_back({w.value(QStringLiteral("key")).toString(), w.value(QStringLiteral("label")).toString(),
                                           w.value(QStringLiteral("default")).toBool()});
                }
                const QJsonObject cl = e.value(QStringLiteral("color_list")).toObject();
                fx.listLabel = cl.value(QStringLiteral("label")).toString();
                fx.listMin = cl.value(QStringLiteral("min")).toInt(1);
                fx.listMax = cl.value(QStringLiteral("max")).toInt();
                const QJsonObject lim = e.value(QStringLiteral("limits")).toObject();
                fx.limitsLabel = lim.value(QStringLiteral("label")).toString();
                for (const QJsonValue &v : lim.value(QStringLiteral("default")).toArray())
                    fx.limitsDefault << v.toInt();
                const QJsonArray dr = lim.value(QStringLiteral("default_range")).toArray();
                if (dr.size() == 2) {
                    fx.rangeDefault[0] = dr.at(0).toInt();
                    fx.rangeDefault[1] = dr.at(1).toInt();
                }
                for (const QJsonValue &cv : cl.value(QStringLiteral("default")).toArray())
                    fx.listDefault << cv.toString();
                fx.dataSource = e.value(QStringLiteral("datasource")).toBool();
                for (const QJsonValue &v : e.value(QStringLiteral("range_switches")).toArray())
                    fx.rangeSwitches << v.toString();
                const QJsonObject needs = e.value(QStringLiteral("needs")).toObject();
                for (auto it = needs.begin(); it != needs.end(); ++it)
                    fx.needs.insert(it.key(), it.value().toString());
                fx.reverse = e.value(QStringLiteral("reverse")).toBool();
                fx.reverseBefore = e.value(QStringLiteral("reverse_before")).toString();
                const QJsonArray ctl = e.value(QStringLiteral("controls")).toArray();
                for (int i = 0; i < 2 && i < ctl.size(); i++)
                    fx.controls[i] = ctl.at(i).toString();
                return fx;
            };
            auto parse = [&parseFx](const QJsonArray &arr) {
                std::vector<ModeInfo> modes;
                for (const QJsonValue &mv : arr) {
                    const QJsonObject m = mv.toObject();
                    modes.push_back({m.value(QStringLiteral("name")).toString(), m.value(QStringLiteral("label")).toString(),
                                     m.value(QStringLiteral("min")).toInt(), m.value(QStringLiteral("max")).toInt(),
                                     m.value(QStringLiteral("kind")).toString(), m.value(QStringLiteral("source")).toString(),
                                     m.value(QStringLiteral("desc")).toString(), m.value(QStringLiteral("params")).toBool(),
                                     m.value(QStringLiteral("attenuation")).toBool(),
                                     parseFx(m.value(QStringLiteral("effect")).toObject())});
                }
                return modes;
            };
            const std::vector<ModeInfo> modes = parse(o.value(QStringLiteral("modes")).toArray());
            const std::vector<ModeInfo> unavailable = parse(o.value(QStringLiteral("unavailable")).toArray());
            std::vector<SourceInfo> sources;
            for (const QJsonValue &sv : o.value(QStringLiteral("sources")).toArray()) {
                const QJsonObject so = sv.toObject();
                sources.push_back({so.value(QStringLiteral("name")).toString(), so.value(QStringLiteral("label")).toString(),
                                   so.value(QStringLiteral("unit")).toString(), so.value(QStringLiteral("from")).toInt(),
                                   so.value(QStringLiteral("to")).toInt(), so.value(QStringLiteral("min")).toInt(0),
                                   so.value(QStringLiteral("max")).toInt(65535)});
            }
            for (LightingPanel *p : panels_)
                if (p->key() == key) {
                    p->setModes(modes, unavailable);
                    p->setSources(sources);
                }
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
        setDevices(resp->value(QStringLiteral("devices")).toArray());
        const QJsonObject readings = resp->value(QStringLiteral("readings")).toObject();
        setOutputs(resp->value(QStringLiteral("outputs")).toArray());
        const int bright = resp->value(QStringLiteral("d5_brightness_now")).toInt(-1);
        const QJsonValue lsOn = resp->value(QStringLiteral("ls_strips_now"));
        const int lsStrips = lsOn.isBool() ? int(lsOn.toBool()) : -1;
        const int lsBright = resp->value(QStringLiteral("ls_brightness_now")).toInt(-1);
        const QJsonObject cc = resp->value(QStringLiteral("coolercontrol")).toObject();
        for (LightingPanel *p : panels_) {
            p->setReadings(readings);
            p->load(settings_);
            p->setCoolerControl(cc);
            p->setBrightnessNow(bright);
            p->setLeakshieldNow(lsStrips, lsBright);
        }
        const QJsonArray softSources = resp->value(QStringLiteral("soft_sources")).toArray();
        const QJsonObject softFed = resp->value(QStringLiteral("soft_fed")).toObject();
        const bool fwLoad = resp->value(QStringLiteral("farbwerk_load_on")).toBool();
        for (SoftSensorPanel *sp : softPanels_) {
            sp->setSources(softSources);
            sp->load(settings_);
            sp->setFed(softFed, fwLoad);
        }
        status(QStringLiteral("Loaded."));
    }

    // setDevices lists the devices in the Reset USB menu (the ones not connected grayed out).
    void setDevices(const QJsonArray &devices)
    {
        QMenu *menu = resetUSB_->menu();
        menu->clear();
        for (const QJsonValue &dv : devices) {
            const QJsonObject d = dv.toObject();
            const QString key = d.value(QStringLiteral("key")).toString();
            const QString label = d.value(QStringLiteral("label")).toString();
            const bool connected = d.value(QStringLiteral("connected")).toBool();
            QAction *a = menu->addAction(connected ? label : QStringLiteral("%1 (not connected)").arg(label));
            a->setEnabled(connected);
            connect(a, &QAction::triggered, this, [this, key, label] { resetDevice(key, label); });
        }
        resetUSB_->setEnabled(!menu->isEmpty());
    }

    void resetDevice(const QString &key, const QString &label)
    {
        const auto answer = QMessageBox::question(
            this, QStringLiteral("Reset USB"),
            QStringLiteral("Reset the %1's USB connection?\n\nUse this when it stops responding. It drops off USB for "
                           "a moment and comes back; its lighting may flicker.")
                .arg(label),
            QMessageBox::Reset | QMessageBox::Cancel, QMessageBox::Cancel);
        if (answer != QMessageBox::Reset)
            return;
        QString err;
        status(QStringLiteral("Resetting the %1\u2026").arg(label));
        if (!call(QJsonObject{{QStringLiteral("op"), QStringLiteral("usb_reset")}, {QStringLiteral("device"), key}}, &err)) {
            status(QStringLiteral("USB reset failed: %1").arg(err), true);
            return;
        }
        status(QStringLiteral("Reset the %1's USB connection at %2.")
                   .arg(label, QTime::currentTime().toString(QStringLiteral("HH:mm:ss"))));
    }

    void refreshReadings()
    {
        QString err;
        const auto resp = call(QJsonObject{{QStringLiteral("op"), QStringLiteral("get")}}, &err);
        if (!resp)
            return; // the next change or Reload reports it
        const QJsonObject readings = resp->value(QStringLiteral("readings")).toObject();
        const int bright = resp->value(QStringLiteral("d5_brightness_now")).toInt(-1);
        const QJsonValue lsOn = resp->value(QStringLiteral("ls_strips_now"));
        const int lsStrips = lsOn.isBool() ? int(lsOn.toBool()) : -1;
        const int lsBright = resp->value(QStringLiteral("ls_brightness_now")).toInt(-1);
        const QJsonObject cc = resp->value(QStringLiteral("coolercontrol")).toObject();
        for (LightingPanel *p : panels_) {
            p->setReadings(readings);
            p->setCoolerControl(cc);
            p->setBrightnessNow(bright);
            p->setLeakshieldNow(lsStrips, lsBright);
        }
        const QJsonArray softSources = resp->value(QStringLiteral("soft_sources")).toArray();
        const QJsonObject softFed = resp->value(QStringLiteral("soft_fed")).toObject();
        const bool fwLoad = resp->value(QStringLiteral("farbwerk_load_on")).toBool();
        for (SoftSensorPanel *sp : softPanels_) {
            sp->refreshReadings(softSources);
            sp->setFed(softFed, fwLoad);
        }
    }

    // saveSettings sends every panel's settings to the plugin; false (with the reason shown in
    // the status line) if they weren't saved.
    bool saveSettings()
    {
        QJsonObject out = settings_;
        out.remove(QStringLiteral("open_window"));
        out.remove(QStringLiteral("usb_reset"));
        QStringList bad;
        for (const LightingPanel *p : panels_)
            p->collect(out, bad);
        for (const SoftSensorPanel *sp : softPanels_)
            sp->collect(out);
        if (!bad.isEmpty()) {
            status(QStringLiteral("Not saved: %1").arg(bad.join(QStringLiteral("; "))), true);
            return false;
        }
        QString err;
        const QJsonObject req{{QStringLiteral("op"), QStringLiteral("set")}, {QStringLiteral("settings"), out}};
        if (!call(req, &err)) {
            status(err, true);
            return false;
        }
        // Not reloaded: that would reset what's being edited (the selected color). The panels
        // keep their state; this is what the plugin now has.
        settings_ = out;
        status(QStringLiteral("Applied %1.").arg(QTime::currentTime().toString(QStringLiteral("HH:mm:ss"))));
        return true;
    }

    // Closing within the apply delay used to drop the last edit (e.g. a Farbwerk output turned
    // off just before closing): save it now. If it can't be saved, ask before closing.
    void closeEvent(QCloseEvent *e) override
    {
        if (saveTimer_ && saveTimer_->isActive()) {
            saveTimer_->stop();
            if (!saveSettings() &&
                QMessageBox::question(this, QStringLiteral("Aquapx Settings"),
                                      QStringLiteral("The last change wasn't saved:\n%1\n\nClose anyway?").arg(status_->text()),
                                      QMessageBox::Close | QMessageBox::Cancel, QMessageBox::Cancel) != QMessageBox::Close) {
                e->ignore();
                return;
            }
        }
        QWidget::closeEvent(e);
    }

    std::vector<LightingPanel *> panels_;
    std::vector<SoftSensorPanel *> softPanels_;
    QJsonObject settings_;
    QTimer *saveTimer_ = nullptr;
    QLabel *status_ = nullptr;
    QToolButton *resetUSB_ = nullptr;
};

int main(int argc, char **argv)
{
    QApplication app(argc, argv);
    // The app ID (Wayland) and WM_CLASS (X11) both follow the application name.
    const QString appId = qEnvironmentVariableIsEmpty("APPIMAGE") ? kLocalAppId : kAppImageAppId;
    QApplication::setApplicationName(appId);
    QApplication::setDesktopFileName(appId);
    QApplication::setApplicationDisplayName(QStringLiteral("Aquapx Settings"));
    themes().apply(ThemeManager::saved()); // before the window, so it opens in its theme
    // The icon (an LED ring around a drop): built in, for X11 and the window itself; on
    // Wayland the taskbar takes it from the .desktop file of the same name.
    QIcon icon;
    for (int s : {16, 22, 24, 32, 48, 64, 128, 256})
        icon.addFile(QStringLiteral(":/icons/aquapx-settings-%1.png").arg(s), QSize(s, s));
    QApplication::setWindowIcon(icon);
    registerAppImageDesktopEntry();
    Window w;
    w.show();
    return app.exec();
}
