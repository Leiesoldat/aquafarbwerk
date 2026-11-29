// aquapx-settings-qt: a standalone Qt6 window for aquapx's settings. Two tabs:
//   - Farbwerk: per RGB output, mode and colours (colour wheel, RGB, hex, palette,
//     brightness), strip type, gradient range and fading effect (farbwerk.h).
//   - Ranges: Blend and on-device sensor-mode ranges, each with a range bar showing the live
//     sensor reading where the plugin knows which sensor the output follows.
// It talks to the plugin over its settings socket (/run/aquapx-ui.sock; see
// internal/service/uisock.go): one JSON object per line each way.

#include "farbwerk.h"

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
// Range bar

// RangeBar draws [from, to] on a scale from 0, coloured cold to hot, with the live reading
// marked when there is one.
class RangeBar : public QWidget
{
public:
    explicit RangeBar(QWidget *parent = nullptr) : QWidget(parent)
    {
        setMinimumHeight(34);
        setSizePolicy(QSizePolicy::Expanding, QSizePolicy::Fixed);
    }

    void setRange(double from, double to)
    {
        from_ = from;
        to_ = to;
        update();
    }
    void setReading(std::optional<double> value, const QString &unit)
    {
        value_ = value;
        unit_ = unit;
        update();
    }

    QSize sizeHint() const override { return {240, 34}; }

protected:
    void paintEvent(QPaintEvent *) override
    {
        QPainter p(this);
        p.setRenderHint(QPainter::Antialiasing);
        const QPalette pal = palette();

        // Scale: 0 to a little past the highest of the range and the reading.
        double top = std::max(to_, 1.0);
        if (value_)
            top = std::max(top, *value_);
        top *= 1.2;
        const QRectF track(4, 8, width() - 8, 8);
        auto x = [&](double v) { return track.left() + track.width() * std::clamp(v / top, 0.0, 1.0); };

        QPainterPath trackPath;
        trackPath.addRoundedRect(track, 4, 4);
        p.fillPath(trackPath, pal.color(QPalette::Mid));

        if (to_ > from_) {
            const QRectF span(x(from_), track.top(), x(to_) - x(from_), track.height());
            QLinearGradient g(span.topLeft(), span.topRight());
            g.setColorAt(0, QColor(0x3a, 0x7b, 0xd5)); // cold
            g.setColorAt(1, QColor(0xe0, 0x5a, 0x2b)); // hot
            QPainterPath spanPath;
            spanPath.addRoundedRect(span, 4, 4);
            p.fillPath(spanPath, g);
        }

        if (value_) {
            const double vx = x(*value_);
            p.setPen(QPen(pal.color(QPalette::Text), 2));
            p.drawLine(QPointF(vx, track.top() - 5), QPointF(vx, track.bottom() + 5));
            QFont f = font();
            if (f.pointSizeF() > 0)
                f.setPointSizeF(f.pointSizeF() * 0.85);
            p.setFont(f);
            const QString text = QStringLiteral("%1 %2").arg(*value_, 0, 'f', 1).arg(unit_);
            const QFontMetrics fm(f);
            const double tw = fm.horizontalAdvance(text);
            const double tx = std::max(0.0, std::min(vx - tw / 2, width() - tw));
            p.drawText(QPointF(tx, track.bottom() + 5 + fm.ascent()), text);
        }
    }

private:
    double from_ = 0, to_ = 0;
    std::optional<double> value_;
    QString unit_;
};

// ---------------------------------------------------------------------------------------------
// Ranges tab

struct Row {
    QString section; // "blend" or "sensor"
    QString key;     // "d5pump", ...
    QDoubleSpinBox *from = nullptr;
    QDoubleSpinBox *to = nullptr;
    QCheckBox *useDefault = nullptr; // Blend rows only
    RangeBar *bar = nullptr;
    QLabel *note = nullptr;
    QJsonArray original; // the range as loaded, to tell what changed
};

class RangesPage : public QWidget
{
public:
    std::function<void()> onChanged;

    RangesPage()
    {
        auto *v = new QVBoxLayout(this);
        v->addWidget(section(QStringLiteral("Blend modes"),
                             QStringLiteral("The range a Blend mode spreads its colours across, in the unit of "
                                            "its sensor. \"Default\" uses that sensor's default range."),
                             QStringLiteral("blend"),
                             {{"d5pump", "D5 Next pump ring"},
                              {"d5rgbpx", "D5 Next RGBpx LED"},
                              {"leakshield", "LEAKSHIELD"}},
                             1, 100000));
        v->addWidget(section(QStringLiteral("Sensor modes (on the device)"),
                             QStringLiteral("The range of the devices' own sensor modes, stored on the device. "
                                            "D5 Next: water °C. LEAKSHIELD: rpm (pump speed) or mbar (pressure)."),
                             QStringLiteral("sensor"),
                             {{"d5pump", "D5 Next pump ring"},
                              {"d5rgbpx", "D5 Next RGBpx LED"},
                              {"leakshield", "LEAKSHIELD"}},
                             0, 65535));
        auto *fw = new QLabel(QStringLiteral("The Farbwerk's temperature ranges are on the Farbwerk tab."));
        fw->setForegroundRole(QPalette::PlaceholderText);
        v->addWidget(fw);
        v->addStretch();
    }

    void load(const QJsonObject &settings, const QJsonObject &readings, const QJsonObject &blend)
    {
        readings_ = readings;
        blend_ = blend;
        for (Row &row : rows_) {
            const QJsonArray r = settings.value(row.section).toObject().value(row.key).toArray();
            row.original = r;
            const QSignalBlocker b1(row.from), b2(row.to);
            row.from->setValue(r.size() == 2 ? r.at(0).toDouble() : 0);
            row.to->setValue(r.size() == 2 ? r.at(1).toDouble() : 0);
            if (row.useDefault) {
                const QSignalBlocker b3(row.useDefault);
                row.useDefault->setChecked(r.size() != 2);
                row.from->setEnabled(r.size() == 2);
                row.to->setEnabled(r.size() == 2);
            }
            updateBar(row);
        }
    }

    void setReadings(const QJsonObject &readings, const QJsonObject &blend)
    {
        readings_ = readings;
        blend_ = blend;
        for (Row &row : rows_)
            updateBar(row);
    }

    // collect writes the ranges into out; problems go into bad.
    void collect(QJsonObject &out, QStringList &bad) const
    {
        for (const Row &row : rows_) {
            QJsonObject sec = out.value(row.section).toObject();
            const double from = row.from->value(), to = row.to->value();
            const bool unchanged = row.original.size() == 2 && row.original.at(0).toDouble() == from &&
                                   row.original.at(1).toDouble() == to;
            if (row.useDefault && row.useDefault->isChecked()) {
                sec.remove(row.key);
            } else if (unchanged) {
                // Leave it as loaded.
            } else if (from == 0 && to == 0) {
                sec.remove(row.key); // 0-0 means not set (e.g. a device that isn't connected)
            } else if (!(to > from)) {
                bad << QStringLiteral("%1 %2 (from must be below to)").arg(row.section, row.key);
                continue;
            } else {
                sec.insert(row.key, QJsonArray{from, to});
            }
            if (sec.isEmpty())
                out.remove(row.section);
            else
                out.insert(row.section, sec);
        }
    }

private:
    QGroupBox *section(const QString &title, const QString &help, const QString &name,
                       const std::vector<std::pair<const char *, const char *>> &rows, int decimals,
                       double max)
    {
        auto *box = new QGroupBox(title);
        auto *v = new QVBoxLayout(box);
        auto *helpLabel = new QLabel(help);
        helpLabel->setWordWrap(true);
        helpLabel->setForegroundRole(QPalette::PlaceholderText);
        v->addWidget(helpLabel);

        auto *grid = new QGridLayout;
        grid->addWidget(new QLabel(QStringLiteral("<b>Output</b>")), 0, 0);
        grid->addWidget(new QLabel(QStringLiteral("<b>From</b>")), 0, 1);
        grid->addWidget(new QLabel(QStringLiteral("<b>To</b>")), 0, 2);
        int r = 1;
        for (const auto &[key, label] : rows) {
            Row row;
            row.section = name;
            row.key = QString::fromLatin1(key);
            row.from = spin(decimals, max);
            row.to = spin(decimals, max);
            row.bar = new RangeBar;
            row.note = new QLabel;
            row.note->setForegroundRole(QPalette::PlaceholderText);
            grid->addWidget(new QLabel(QString::fromUtf8(label)), r, 0);
            grid->addWidget(row.from, r, 1);
            grid->addWidget(row.to, r, 2);
            if (name == QLatin1String("blend")) {
                row.useDefault = new QCheckBox(QStringLiteral("Default"));
                grid->addWidget(row.useDefault, r, 3);
            }
            grid->addWidget(row.bar, r, 4);
            grid->addWidget(row.note, r + 1, 1, 1, 4);
            rows_.push_back(row);
            r += 2;
        }
        grid->setColumnStretch(4, 1);
        v->addLayout(grid);

        // Wire this section's rows. Handlers look rows up by index, so rows_ growing (and
        // moving) as later sections are added doesn't matter.
        for (size_t i = 0; i < rows_.size(); i++) {
            if (rows_[i].section != name)
                continue;
            auto update = [this, i] {
                updateBar(rows_[i]);
                if (onChanged)
                    onChanged();
            };
            connect(rows_[i].from, &QDoubleSpinBox::valueChanged, this, update);
            connect(rows_[i].to, &QDoubleSpinBox::valueChanged, this, update);
            if (rows_[i].useDefault) {
                connect(rows_[i].useDefault, &QCheckBox::toggled, this, [this, i, update](bool on) {
                    rows_[i].from->setEnabled(!on);
                    rows_[i].to->setEnabled(!on);
                    update();
                });
            }
        }
        return box;
    }

    static QDoubleSpinBox *spin(int decimals, double max)
    {
        auto *s = new QDoubleSpinBox;
        s->setDecimals(decimals);
        s->setRange(0, max);
        s->setSingleStep(decimals == 0 ? 1 : 0.5);
        s->setKeyboardTracking(false);
        return s;
    }

    // The sensor an output follows now, as a readings key, if known.
    QString activeSource(const Row &row) const
    {
        if (row.section == QLatin1String("blend"))
            return blend_.value(row.key).toString();
        if (row.section == QLatin1String("sensor") && row.key.startsWith(QLatin1String("d5")))
            return QStringLiteral("water"); // the D5 Next's sensor modes follow the water temperature
        return {};
    }

    void updateBar(Row &row)
    {
        const QString src = activeSource(row);
        const QJsonObject reading = readings_.value(src).toObject();
        std::optional<double> value;
        if (!src.isEmpty() && reading.value(QStringLiteral("value")).isDouble())
            value = reading.value(QStringLiteral("value")).toDouble();
        const QString unit = reading.value(QStringLiteral("unit")).toString();

        double from = row.from->value(), to = row.to->value();
        if (row.useDefault && row.useDefault->isChecked() && !src.isEmpty()) {
            from = reading.value(QStringLiteral("from")).toDouble();
            to = reading.value(QStringLiteral("to")).toDouble();
        }
        row.bar->setRange(from, to);
        row.bar->setReading(value, unit);

        if (row.section == QLatin1String("blend")) {
            row.note->setText(src.isEmpty()
                                  ? QStringLiteral("Not in a Blend mode right now.")
                                  : QStringLiteral("Following %1 (%2)")
                                        .arg(reading.value(QStringLiteral("label")).toString(), unit));
        } else if (row.section == QLatin1String("sensor") && !src.isEmpty()) {
            row.note->setText(QStringLiteral("Water temperature"));
        }
    }

    std::vector<Row> rows_;
    QJsonObject readings_, blend_;
};

// ---------------------------------------------------------------------------------------------
// Window

class Window : public QWidget
{
public:
    Window()
    {
        setWindowTitle(QStringLiteral("aquapx settings"));
        resize(980, 680);

        farbwerk_ = new FarbwerkPage;
        ranges_ = new RangesPage;
        auto *rangesScroll = new QScrollArea;
        rangesScroll->setWidgetResizable(true);
        rangesScroll->setWidget(ranges_);
        auto *tabs = new QTabWidget;
        tabs->addTab(farbwerk_, QStringLiteral("Farbwerk"));
        tabs->addTab(rangesScroll, QStringLiteral("Ranges"));

        auto changed = [this] { status(QStringLiteral("Unsaved changes")); };
        farbwerk_->onChanged = changed;
        ranges_->onChanged = changed;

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
        const QJsonObject blend = resp->value(QStringLiteral("blend")).toObject();
        farbwerk_->setOutputs(resp->value(QStringLiteral("outputs")).toArray());
        farbwerk_->load(settings_);
        farbwerk_->setReadings(readings);
        ranges_->load(settings_, readings, blend);
        status(QStringLiteral("Loaded."));
    }

    void refreshReadings()
    {
        QString err;
        const auto resp = call(QJsonObject{{QStringLiteral("op"), QStringLiteral("get")}}, &err);
        if (!resp)
            return; // the next Save or Reload reports it
        const QJsonObject readings = resp->value(QStringLiteral("readings")).toObject();
        farbwerk_->setReadings(readings);
        ranges_->setReadings(readings, resp->value(QStringLiteral("blend")).toObject());
    }

    void saveSettings()
    {
        QJsonObject out = settings_;
        out.remove(QStringLiteral("open_window"));
        QStringList bad;
        ranges_->collect(out, bad);
        farbwerk_->collect(out, bad);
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

    FarbwerkPage *farbwerk_ = nullptr;
    RangesPage *ranges_ = nullptr;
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
