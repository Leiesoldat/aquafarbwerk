// The settings window's lighting panel: one per output (D5 Next pump ring and RGBpx LED,
// LEAKSHIELD, Farbwerk RGB outputs). Mode and colors (color wheel, RGB, hex, palette,
// brightness); the mode's range with its live reading (Farbwerk temperature, Blend or on-device
// sensor range); for Farbwerk outputs strip type, fading (speed and curve), refresh speed,
// low-pass filter and optimized colors.
//
// Settings keys (see internal/aqua/settings.go): mode and colors are page-set lighting
// ("lighting"/<key>, applied while "Set here" is on); ranges are "farbwerk"/N, "blend"/<key>
// and "sensor"/<key>; the Farbwerk output options are "farbwerk_options"/N.
#pragma once

#include "modepicker.h"
#include "widgets.h"

#include <algorithm>
#include <array>

#include <QColorDialog>
#include <QHash>
#include <QMap>
#include <QComboBox>
#include <QDoubleSpinBox>
#include <QFontMetrics>
#include <QFrame>
#include <QGridLayout>
#include <QGroupBox>
#include <QHBoxLayout>
#include <QJsonArray>
#include <QJsonObject>
#include <QLabel>
#include <QLine>
#include <QLineEdit>
#include <QMenu>
#include <QSlider>
#include <QSpinBox>
#include <QToolButton>
#include <QPushButton>
#include <QRegularExpression>
#include <QRegularExpressionValidator>
#include <QVBoxLayout>

#include <map>
#include <tuple>


// An effect's decoded settings (aqua.EffectDef): its sliders and colors, in aquasuite's order.
struct FxSetting {
    QString key, label;
    int min = 0, max = 100, def = 0;
};
struct FxColor {
    QString key, label, def;
};
struct FxSwitch {
    QString key, label;
    bool def = false;
};
struct FxDef {
    std::vector<FxColor> colors;
    std::vector<FxSetting> settings;
    std::vector<FxSwitch> switches;
    QString listLabel;              // its color list's label ("" if it has none)
    int listMin = 1, listMax = 0;
    QStringList listDefault;
    QString limitsLabel;      // Color switch's limits between the list's colors ("" if none)
    QList<int> limitsDefault;
    QStringList rangeSwitches; // switch per range (Bar graph's Blink), shown on its range's row
    int rangeDefault[2] = {0, 100}; // the bar the limits lie on (its ends are editable)
    bool dataSource = false;
    bool reverse = false; // its reverse direction is decoded
    QString reverseBefore; // Reverse direction goes before this switch (aquasuite's order); "" = after all
    QString controls[2];  // what the two "control ... by data source" switches control
    QMap<QString, QString> needs; // color / slider key -> the switch that shows it
};

struct ModeInfo {
    QString name, label;
    int minColors = 0, maxColors = 0;
    QString kind;   // "blend", "sensor", "temp" or "" (no range)
    QString source; // the reading it follows (a readings key)
    QString desc;   // one-line description for the mode picker
    bool params = false;      // its effect settings (speed, color range, ...) can be set
    bool attenuation = false; // it follows a data source, so Attenuation can be set
    FxDef fx;                 // its settings, when params
};

// A range for one kind of mode, as shown and as loaded.
struct RangeState {
    double from = 0, to = 0;
    QJsonArray original; // as loaded ([] if not set)
    bool useDefault = false; // Blend: the sensor's default range
};


// A data source the effect settings can follow, with aquasuite's default range.
struct SourceInfo {
    QString name, label, unit;
    int from = 0, to = 0;
    int min = 0, max = 65535; // what its ranges and limits can be (Pressure goes negative)
};

// A "Control ... by data source" setting: its switch, range and bar.
struct BySource {
    ToggleSwitch *on = nullptr;
    QSpinBox *from = nullptr, *to = nullptr;
    RangeBar *bar = nullptr;
    QWidget *row = nullptr;
};

class LightingPanel : public QWidget
{
public:
    std::function<void()> onChanged;
    // onStripBar: the Strips switch or the D5 Next's brightness changed here; the other D5 Next
    // tab mirrors it (mirrorStripBar), so both show and save the same values.
    std::function<void()> onStripBar;
    std::function<void(const QString &fromKey)> onCopyFrom;

    // key: "d5pump", "d5rgbpx", "leakshield", "fw1".."fw4". copyFrom: other outputs this one
    // can copy from (key, label). note: shown under the panel (e.g. where brightness lives).
    LightingPanel(const QString &key, const std::vector<std::pair<QString, QString>> &copyFrom,
                  const QString &note = QString(), QWidget *parent = nullptr)
        : QWidget(parent), key_(key)
    {
        fw_ = key.startsWith(QLatin1String("fw")) ? key.mid(2).toInt() : 0;
        // The D5 Next's panels follow aquasuite's RGBpx page, which shows the pump ring and the
        // RGBpx LEDs the same way (header with the effect, an LED preview and a gear menu; color
        // wheel; data source and the effect's settings). The Strips switch and the D5 Next's
        // overall brightness sit below both panels, as in aquasuite (one setting, mirrored
        // between the two tabs through onStripBar).
        // The LEAKSHIELD's RGBpx page is the same in aquasuite, and its effect block has the
        // D5 Next's layout, so it gets this layout and the effect settings too (2026-12-04); its
        // own Strips / brightness aren't decoded, so it has no Strips bar.
        d5_ = key == QLatin1String("d5rgbpx") || key == QLatin1String("d5pump");
        aq_ = d5_ || key == QLatin1String("leakshield");
        // The Strips switch and brightness under the effect: the D5 Next's (shared by its two
        // tabs) or the LEAKSHIELD's own (decoded 2026-12-04).
        strips_ = aq_;
        stripsKey_ = d5_ ? QStringLiteral("d5_strips_off") : QStringLiteral("ls_strips"); // ls: true = on, unset = left alone
        brightKey_ = d5_ ? QStringLiteral("d5_brightness") : QStringLiteral("ls_brightness");

        own_ = new ToggleSwitch(QStringLiteral("Set mode and colors here (CoolerControl's lighting setting for "
                                               "this output is ignored)"));
        mode_ = new QComboBox;
        mode_->setMinimumWidth(220);
        auto *top = new QHBoxLayout;
        top->addWidget(mode_, 2);
        // The D5 Next and LEAKSHIELD effects get aquasuite's "Select LED mode" list, with an
        // animated LED row per mode, and a row here showing the chosen effect.
        picker_ = key == QLatin1String("d5pump") || key == QLatin1String("d5rgbpx") || key == QLatin1String("leakshield");
        if (picker_ && !aq_) {
            pickButton_ = new QPushButton(QStringLiteral("Select LED mode\u2026"));
            connect(pickButton_, &QPushButton::clicked, this, [this] { openPicker(); });
            top->addWidget(pickButton_);
            modeStrip_ = new EffectStrip(30, 12);
        }
        if (fw_) {
            strip_ = new QComboBox;
            strip_->addItem(QStringLiteral("12V, Green, Red, Blue"), QStringLiteral("grb"));
            strip_->addItem(QStringLiteral("12V, Blue, Red, Green"), QStringLiteral("brg"));
            top->addSpacing(12);
            top->addWidget(new QLabel(QStringLiteral("Strip type")));
            top->addWidget(strip_, 1);
        }
        QPushButton *copy = nullptr;
        if (!copyFrom.empty()) {
            copyFrom_ = new QComboBox;
            for (const auto &[k, label] : copyFrom)
                copyFrom_->addItem(label, k);
            copy = new QPushButton(QStringLiteral("Copy"));
            top->addSpacing(12);
            top->addWidget(new QLabel(QStringLiteral("Copy settings from")));
            top->addWidget(copyFrom_);
            top->addWidget(copy);
        }
        top->addStretch();

        // Color fields.
        which_ = new QComboBox;
        count_ = new QComboBox;
        for (auto **s : {&r_, &g_, &b_}) {
            *s = new QDoubleSpinBox;
            (*s)->setRange(0, 100);
            (*s)->setDecimals(1);
            (*s)->setSuffix(QStringLiteral(" %"));
            (*s)->setKeyboardTracking(false);
        }
        hex_ = new QLineEdit;
        hex_->setValidator(new QRegularExpressionValidator(QRegularExpression(QStringLiteral("#?[0-9A-Fa-f]{0,6}")), hex_));
        hex_->setMaximumWidth(90);
        wheel_ = new ColorWheel;
        bright_ = new QDoubleSpinBox;
        bright_->setRange(0, 100);
        bright_->setDecimals(1);
        bright_->setSuffix(QStringLiteral(" %"));
        bright_->setKeyboardTracking(false);
        brightBar_ = new BrightnessBar;
        swatches_ = new SwatchGrid;
        preview_ = new QFrame;
        preview_->setFixedSize(36, 36);
        preview_->setFrameShape(QFrame::Box);

        auto *left = new QGridLayout;
        left->addWidget(which_, 0, 0, 1, 2);
        left->addWidget(count_, 1, 0, 1, 2);
        left->addWidget(new QLabel(QStringLiteral("R")), 2, 0);
        left->addWidget(r_, 2, 1);
        left->addWidget(new QLabel(QStringLiteral("G")), 3, 0);
        left->addWidget(g_, 3, 1);
        left->addWidget(new QLabel(QStringLiteral("B")), 4, 0);
        left->addWidget(b_, 4, 1);
        left->addWidget(new QLabel(QStringLiteral("#")), 5, 0);
        left->addWidget(hex_, 5, 1);
        left->addWidget(preview_, 6, 1);
        left->setRowStretch(7, 1);

        // The brightness row runs under the RGB fields and the wheel, its label in line with
        // the R / G / B labels.
        auto *brightRow = new QHBoxLayout;
        brightRow->addWidget(new QLabel(QStringLiteral("Brightness")));
        brightRow->addWidget(bright_);
        brightRow->addWidget(brightBar_, 1);

        // Right: the mode's source and range, then options.
        source_ = new QLabel;
        source_->setWordWrap(true);
        ccNote_ = new QLabel;
        ccNote_->setTextFormat(Qt::RichText);
        ccNote_->setToolTip(QStringLiteral("CoolerControl's lighting setting for this output. It's ignored while "
                                           "\"Set mode and colors here\" is on, and used again when it's off."));
        ccNote_->hide();
        from_ = new QDoubleSpinBox;
        to_ = new QDoubleSpinBox;
        for (auto *s : {from_, to_})
            s->setKeyboardTracking(false);
        rangeDefault_ = new ToggleSwitch(QStringLiteral("Use the sensor's default range"));
        rangeBar_ = new RangeBar;
        rangeBox_ = new QGroupBox(QStringLiteral("Range"));
        auto *rg = new QGridLayout(rangeBox_);
        rg->addWidget(new QLabel(QStringLiteral("From")), 0, 0);
        rg->addWidget(from_, 0, 1);
        rg->addWidget(new QLabel(QStringLiteral("to")), 0, 2);
        rg->addWidget(to_, 0, 3);
        rg->addWidget(rangeDefault_, 1, 0, 1, 4);
        rg->addWidget(rangeBar_, 2, 0, 1, 4);
        rangeHelp_ = new QLabel;
        rangeHelp_->setWordWrap(true);
        rangeHelp_->setForegroundRole(QPalette::PlaceholderText);
        rg->addWidget(rangeHelp_, 3, 0, 1, 4);

        auto *right = new QVBoxLayout;
        if (aq_)
            buildDataSource(right);
        else
            right->addWidget(source_);
        right->addWidget(rangeBox_);
        if (aq_ || key == QLatin1String("d5pump"))
            buildEffectControls(right);
        if (fw_) {
            optimized_ = new ToggleSwitch(QStringLiteral("Optimized colors for Aqua Computer LED strip"));
            fading_ = new ToggleSwitch(QStringLiteral("Fading effect"));
            refresh_ = new StepSlider;
            fadeSpeed_ = new StepSlider;
            curve_ = new FadeCurve;
            filter_ = new QSpinBox;
            filter_->setRange(-1, 255); // -1: unknown (left as the Farbwerk has it)
            filter_->setSpecialValueText(QStringLiteral("Unknown"));
            filter_->setKeyboardTracking(false);
            fwOpts_ = new QWidget; // grayed out in System Load (fitFarbwerkOptions)
            auto *og = new QGridLayout(fwOpts_);
            og->setContentsMargins(0, 0, 0, 0);
            filterLabel_ = new QLabel(QStringLiteral("Controller source low-pass filter"));
            og->addWidget(filterLabel_, 0, 0);
            og->addWidget(filter_, 0, 1, Qt::AlignLeft);
            og->addWidget(new QLabel(QStringLiteral("Refresh speed")), 1, 0);
            og->addWidget(refresh_, 1, 1);
            og->addWidget(optimized_, 2, 0, 1, 2);
            og->addWidget(fading_, 3, 0, 1, 2);
            fadeSpeedLabel_ = new QLabel(QStringLiteral("Effect speed"));
            og->addWidget(fadeSpeedLabel_, 4, 0);
            og->addWidget(fadeSpeed_, 4, 1);
            og->setColumnStretch(1, 1);
            right->addWidget(fwOpts_);
        }
        if (!note.isEmpty()) {
            auto *n = new QLabel(note);
            n->setWordWrap(true);
            n->setForegroundRole(QPalette::PlaceholderText);
            right->addWidget(n);
        }
        right->addStretch();
        // The options column keeps a readable width; it doesn't take the window's extra width.
        auto *rightBox = new QWidget;
        rightBox->setLayout(right);
        rightBox->setMinimumWidth(320);
        rightBox->setMaximumWidth(aq_ ? 560 : 440);

        // The color section (fields, wheel, brightness, palette) stays its default size; extra
        // width goes to the gap before the options column, extra height below everything.
        auto *color = new QWidget;
        auto *colorRow = new QGridLayout(color);
        colorRow->setContentsMargins(0, 0, 0, 0);
        colorRow->addLayout(left, 0, 0);
        colorRow->addWidget(wheel_, 0, 1, Qt::AlignHCenter | Qt::AlignTop);
        colorRow->addWidget(swatches_, 0, 2, Qt::AlignTop);
        colorRow->addLayout(brightRow, 1, 0, 1, 2);
        color->setSizePolicy(QSizePolicy::Fixed, QSizePolicy::Fixed); // its natural size, no more

        auto *body = new QHBoxLayout;
        body->addWidget(color, 0, Qt::AlignTop);
        body->addSpacing(16);
        body->addStretch(1);
        body->addWidget(rightBox, aq_ ? 1 : 0, Qt::AlignTop);

        auto *v = new QVBoxLayout(this);
        if (aq_) {
            v->addWidget(buildHeader(top));
            auto *main = new QFrame;
            main->setFrameShape(QFrame::StyledPanel);
            auto *mv = new QVBoxLayout(main);
            mv->addLayout(body);
            v->addWidget(main);
            if (strips_)
                v->addWidget(buildStripBar());
        } else {
            auto *ownRow = new QHBoxLayout;
            ownRow->addWidget(own_);
            ownRow->addSpacing(12);
            ownRow->addWidget(ccNote_);
            ownRow->addStretch(1);
            v->addLayout(ownRow);
            v->addLayout(top);
            if (modeStrip_)
                v->addWidget(modeStrip_);
            v->addLayout(body);
            if (curve_) {
                curveTitle_ = new QLabel(QStringLiteral("Fading effect (brightness)"));
                curveTitle_->setAlignment(Qt::AlignHCenter);
                v->addSpacing(8);
                v->addWidget(curveTitle_);
                v->addWidget(curve_);
            }
        }
        v->addStretch(1);

        // Wiring.
        connect(own_, &QAbstractButton::toggled, this, [this](bool on) {
            if (!on)
                showCoolerControl(); // the output goes back to CoolerControl's lighting
            refresh();
            changed();
        });
        connect(mode_, &QComboBox::currentIndexChanged, this, [this] {
            saveRangeEdits(); // the old mode's kind
            kind_ = currentMode() ? currentMode()->kind : QString();
            fitCount();
            showRange();
            refresh();
            changed();
        });
        connect(which_, &QComboBox::currentIndexChanged, this, [this](int i) {
            if (i >= 0) {
                sel_ = i;
                refresh();
            }
        });
        connect(count_, &QComboBox::currentIndexChanged, this, [this] {
            n_ = count_->currentData().toInt();
            sel_ = std::min(sel_, n_ - 1);
            refresh();
            changed();
        });
        auto fromRgb = [this] { setSelected(QColor::fromRgbF(r_->value() / 100, g_->value() / 100, b_->value() / 100)); };
        connect(r_, &QDoubleSpinBox::valueChanged, this, fromRgb);
        connect(g_, &QDoubleSpinBox::valueChanged, this, fromRgb);
        connect(b_, &QDoubleSpinBox::valueChanged, this, fromRgb);
        connect(hex_, &QLineEdit::editingFinished, this, [this] {
            QString t = hex_->text().trimmed();
            if (!t.startsWith(QLatin1Char('#')))
                t.prepend(QLatin1Char('#'));
            const QColor c(t);
            if (c.isValid() && t.size() == 7)
                setSelected(c);
            else
                refresh();
        });
        wheel_->onPick = [this](double h, double s) {
            const double v = pickerColor().valueF();
            setSelected(QColor::fromHsvF(h, s, v > 0 ? v : 1));
        };
        wheel_->onSelect = [this](int i) {
            if (!fxLinked())
                sel_ = i;
            refresh();
        };
        wheel_->onHue = [this](int i, double h) {
            if (!fxLinked())
                sel_ = i;
            const QColor c = pickerColor();
            setSelected(QColor::fromHsvF(h, c.hsvSaturationF() > 0 ? c.hsvSaturationF() : 1, c.valueF() > 0 ? c.valueF() : 1));
        };
        connect(bright_, &QDoubleSpinBox::valueChanged, this, [this](double v) {
            const QColor c = pickerColor();
            setSelected(QColor::fromHsvF(hueOf(c), c.hsvSaturationF(), v / 100));
        });
        brightBar_->onPick = [this](double v) {
            const QColor c = pickerColor();
            setSelected(QColor::fromHsvF(hueOf(c), c.hsvSaturationF(), v));
        };
        swatches_->onPick = [this](const QColor &c) { setSelected(c); };
        auto rangeEdited = [this] {
            saveRangeEdits();
            updateRangeBar();
            changed();
        };
        connect(from_, &QDoubleSpinBox::valueChanged, this, rangeEdited);
        connect(to_, &QDoubleSpinBox::valueChanged, this, rangeEdited);
        connect(rangeDefault_, &QAbstractButton::toggled, this, [this, rangeEdited] {
            from_->setEnabled(!rangeDefault_->isChecked());
            to_->setEnabled(!rangeDefault_->isChecked());
            rangeEdited();
        });
        if (strip_)
            connect(strip_, &QComboBox::currentIndexChanged, this, [this] { changed(); });
        if (fading_)
            connect(fading_, &QAbstractButton::toggled, this, [this] { changed(); });
        if (optimized_)
            connect(optimized_, &QAbstractButton::toggled, this, [this] {
                optimizedKnown_ = true;
                changed();
            });
        if (refresh_) {
            refresh_->onChange = [this] { changed(); };
            fadeSpeed_->onChange = [this] { changed(); };
            curve_->onChange = [this] { changed(); };
            connect(fading_, &QAbstractButton::toggled, this, [this](bool on) { fadeEnabled(on); });
        }
        if (filter_)
            connect(filter_, &QSpinBox::valueChanged, this, [this] { changed(); });
        if (copy)
            connect(copy, &QPushButton::clicked, this, [this] {
                if (onCopyFrom)
                    onCopyFrom(copyFrom_->currentData().toString());
            });
        refresh();
    }

    const QString &key() const { return key_; }

    // setBrightnessNow shows the D5 Next's current brightness (from the plugin) unless it's set
    // here. Only the RGBpx LED panel has the brightness slider.
    // setCoolerControl takes CoolerControl's last lighting for every output (the plugin's
    // "coolercontrol"), which this output follows while "Set mode and colors here" is off.
    void setCoolerControl(const QJsonObject &all)
    {
        const QJsonObject l = all.value(key_).toObject();
        if (l == cc_)
            return;
        cc_ = l;
        updateCcNote();
        if (!own_->isChecked()) {
            showCoolerControl();
            refresh();
        }
    }

    // showCoolerControl shows CoolerControl's mode and colors for this output (grayed out:
    // they're CoolerControl's), so the window matches what the output does.
    void showCoolerControl()
    {
        if (cc_.isEmpty())
            return;
        const QSignalBlocker b(mode_);
        const int i = mode_->findData(cc_.value(QStringLiteral("mode")).toString());
        if (i >= 0)
            mode_->setCurrentIndex(i);
        const QJsonArray cs = cc_.value(QStringLiteral("colors")).toArray();
        for (int k = 0; k < 4 && k < cs.size(); k++) {
            const QColor c(cs.at(k).toString());
            if (c.isValid())
                col_[k] = c;
        }
        if (!cs.isEmpty())
            n_ = int(cs.size());
        kind_ = currentMode() ? currentMode()->kind : QString();
        fitCount();
    }

    // setLeakshieldNow shows the LEAKSHIELD's Strips switch and brightness as set on it, for
    // whichever of them isn't set here (e.g. changed in aquasuite).
    void setLeakshieldNow(int strips, int pct)
    {
        if (!strips_ || d5_)
            return;
        if (!stripsOwned_ && strips >= 0) {
            const QSignalBlocker b(stripsOn_);
            stripsOn_->setChecked(strips == 1);
            refresh();
        }
        if (!brightOwned_ && pct >= 0)
            setBrightnessShown(pct);
    }

    void setBrightnessNow(int pct)
    {
        if (strips_ && d5_ && !brightOwned_ && pct >= 0) // the D5 Next's; the LEAKSHIELD's isn't read back
            setBrightnessShown(pct);
    }

    void setModes(const std::vector<ModeInfo> &modes, const std::vector<ModeInfo> &unavailable = {})
    {
        modes_ = modes;
        unavailable_ = unavailable;
        const QSignalBlocker b(mode_);
        const QString cur = mode_->currentData().toString();
        mode_->clear();
        for (const ModeInfo &m : modes_)
            mode_->addItem(m.label, m.name);
        const int i = mode_->findData(cur);
        mode_->setCurrentIndex(i >= 0 ? i : std::max(0, mode_->findData(QStringLiteral("static"))));
        kind_ = currentMode() ? currentMode()->kind : QString();
        fitCount();
        showRange();
        refresh();
    }

    void load(const QJsonObject &settings)
    {
        const QJsonObject l = settings.value(QStringLiteral("lighting")).toObject().value(key_).toObject();
        {
            const QSignalBlocker b1(own_), b2(mode_);
            own_->setChecked(!l.isEmpty());
            if (!l.isEmpty()) {
                const int i = mode_->findData(l.value(QStringLiteral("mode")).toString());
                if (i >= 0)
                    mode_->setCurrentIndex(i);
                const QJsonArray cs = l.value(QStringLiteral("colors")).toArray();
                for (int k = 0; k < 4 && k < cs.size(); k++) {
                    const QColor c(cs.at(k).toString());
                    if (c.isValid())
                        col_[k] = c;
                }
                n_ = int(cs.size());
            }
            setEffect(l.value(QStringLiteral("effect")).toObject());
            if (l.isEmpty())
                showCoolerControl(); // follows CoolerControl: show its lighting, as last known
            if (stripsOn_) {
                // The D5 Next's Strips switch (all its LEDs), not this output's own setting.
                const QSignalBlocker b3(stripsOn_);
                if (d5_) {
                    stripsOn_->setChecked(!settings.value(stripsKey_).toBool());
                } else {
                    // The LEAKSHIELD's: set here, or else shown as it is on the LEAKSHIELD
                    // (setLeakshieldNow).
                    const QJsonValue v = settings.value(stripsKey_);
                    stripsOwned_ = v.isBool();
                    if (stripsOwned_)
                        stripsOn_->setChecked(v.toBool());
                }
            }
        }
        if (strips_) {
            const QJsonValue b = settings.value(brightKey_);
            brightOwned_ = b.isDouble();
            brightReset_->setVisible(brightOwned_);
            if (brightOwned_)
                setBrightnessShown(b.toInt());
        }
        kind_ = currentMode() ? currentMode()->kind : QString();
        // Ranges for every kind this output has.
        auto loadRange = [&](const QString &kind, const QString &section, const QString &k) {
            RangeState st;
            st.original = settings.value(section).toObject().value(k).toArray();
            if (st.original.size() == 2) {
                st.from = st.original.at(0).toDouble();
                st.to = st.original.at(1).toDouble();
            }
            st.useDefault = kind == QLatin1String("blend") && st.original.size() != 2;
            ranges_[kind] = st;
        };
        if (fw_) {
            loadRange(QStringLiteral("temp"), QStringLiteral("farbwerk"), QString::number(fw_));
        } else {
            loadRange(QStringLiteral("blend"), QStringLiteral("blend"), key_);
            loadRange(QStringLiteral("sensor"), QStringLiteral("sensor"), key_);
        }
        if (fw_) {
            const QJsonObject o = settings.value(QStringLiteral("farbwerk_options")).toObject().value(QString::number(fw_)).toObject();
            const QSignalBlocker b1(strip_), b2(fading_), b3(optimized_), b5(filter_);
            const int si = strip_->findData(o.value(QStringLiteral("strip")).toString(QStringLiteral("grb")));
            strip_->setCurrentIndex(si >= 0 ? si : 0);
            fading_->setChecked(o.value(QStringLiteral("fading")).toBool());
            refresh_->setValue(o.value(QStringLiteral("refresh")).toInt(0));
            fadeSpeed_->setValue(o.value(QStringLiteral("fade_speed")).toInt(0));
            const QJsonArray curve = o.value(QStringLiteral("fade_curve")).toArray();
            curveKnown_ = curve.size() == 6;
            std::array<int, 6> pts{};
            for (int i = 0; curveKnown_ && i < 6; i++)
                pts[i] = curve.at(i).toInt();
            curve_->setPoints(pts);
            curve_->setEnabled(curveKnown_);
            filter_->setValue(o.contains(QStringLiteral("filter")) ? o.value(QStringLiteral("filter")).toInt() : -1);
            optimizedKnown_ = o.value(QStringLiteral("optimized")).isBool();
            optimized_->setChecked(o.value(QStringLiteral("optimized")).toBool());
            fadeEnabled(fading_->isChecked());
            hasOptions_ = settings.value(QStringLiteral("farbwerk_options")).toObject().contains(QString::number(fw_));
        }
        sel_ = 0;
        fitCount();
        showRange();
        refresh();
    }

    void setReadings(const QJsonObject &readings)
    {
        readings_ = readings;
        refreshSource();
        updateSourceButton();
        updateUnit(); // only the unit: re-setting the values would clobber typing
        updateRangeBar();
        fitEffect();
    }

    // collect writes this output's settings into out; problems go into bad.
    void collect(QJsonObject &out, QStringList &bad) const
    {
        QJsonObject lighting = out.value(QStringLiteral("lighting")).toObject();
        if (own_->isChecked()) {
            QJsonArray cs;
            for (int k = 0; k < colorCount(); k++)
                cs.append(col_[k].name(QColor::HexRgb));
            QJsonObject l{{QStringLiteral("mode"), mode_->currentData().toString()}, {QStringLiteral("colors"), cs}};
            const ModeInfo *cm = currentMode();
            if (effectBox_ && hasEffect_ && cm && (cm->params || cm->attenuation)) {
                for (const BySource *by : {&speedBy_, &brightBy_})
                    if (cm->params && by->on->isChecked() && by->to->value() <= by->from->value())
                        bad << QStringLiteral("%1: the data source range's 100 % must be above its 0 %").arg(title());
                l.insert(QStringLiteral("effect"), effectJson(cm->params));
            }
            lighting.insert(key_, l);
        } else {
            lighting.remove(key_);
        }
        if (lighting.isEmpty())
            out.remove(QStringLiteral("lighting"));
        else
            out.insert(QStringLiteral("lighting"), lighting);

        for (const auto &[kind, st] : ranges_) {
            const QString section = kind == QLatin1String("temp") ? QStringLiteral("farbwerk") : kind;
            const QString k = fw_ ? QString::number(fw_) : key_;
            QJsonObject sec = out.value(section).toObject();
            const bool unchanged = st.original.size() == 2 && st.original.at(0).toDouble() == st.from &&
                                   st.original.at(1).toDouble() == st.to && !st.useDefault;
            if (kind == QLatin1String("blend") && st.useDefault) {
                sec.remove(k);
            } else if (unchanged || (st.from == 0 && st.to == 0)) {
                // As loaded, or not set.
            } else if (!(st.to > st.from)) {
                bad << QStringLiteral("%1 %2 range (from must be below to)").arg(title(), kind);
                continue;
            } else {
                sec.insert(k, QJsonArray{st.from, st.to});
            }
            if (sec.isEmpty())
                out.remove(section);
            else
                out.insert(section, sec);
        }

        if (strips_) {
            if (!d5_) {
                if (stripsOwned_)
                    out.insert(stripsKey_, stripsOn_->isChecked());
                else
                    out.remove(stripsKey_);
            } else if (stripsOn_ && !stripsOn_->isChecked())
                out.insert(stripsKey_, true);
            else
                out.remove(stripsKey_);
            if (brightOwned_)
                out.insert(brightKey_, brightSlider_->value());
            else
                out.remove(brightKey_);
        }

        if (fw_ && hasOptions_) {
            QJsonObject opts = out.value(QStringLiteral("farbwerk_options")).toObject();
            QJsonObject o{{QStringLiteral("strip"), strip_->currentData().toString()},
                          {QStringLiteral("fading"), fading_->isChecked()}};
            if (refresh_->value() > 0)
                o.insert(QStringLiteral("refresh"), refresh_->value());
            if (fadeSpeed_->value() > 0)
                o.insert(QStringLiteral("fade_speed"), fadeSpeed_->value());
            if (curveKnown_) {
                QJsonArray c;
                for (int v : curve_->points())
                    c.append(v);
                o.insert(QStringLiteral("fade_curve"), c);
            }
            if (filter_->value() >= 0)
                o.insert(QStringLiteral("filter"), filter_->value());
            if (optimizedKnown_)
                o.insert(QStringLiteral("optimized"), optimized_->isChecked());
            opts.insert(QString::number(fw_), o);
            out.insert(QStringLiteral("farbwerk_options"), opts);
        }
    }

    // copyFrom takes another panel's mode (if this output has it), colors and, between
    // Farbwerk outputs, their options and range.
    void copyFrom(const LightingPanel &o)
    {
        {
            const QSignalBlocker b1(own_), b2(mode_);
            own_->setChecked(o.own_->isChecked());
            const int i = mode_->findData(o.mode_->currentData());
            if (i >= 0)
                mode_->setCurrentIndex(i);
        }
        for (int k = 0; k < 4; k++)
            col_[k] = o.col_[k];
        n_ = o.n_;
        if (fw_ && o.fw_) {
            const QSignalBlocker b3(strip_), b4(fading_), b5(optimized_), b7(filter_);
            strip_->setCurrentIndex(o.strip_->currentIndex());
            fading_->setChecked(o.fading_->isChecked());
            if (o.optimizedKnown_) {
                optimized_->setChecked(o.optimized_->isChecked());
                optimizedKnown_ = true;
            }
            if (o.refresh_->value() > 0)
                refresh_->setValue(o.refresh_->value());
            if (o.fadeSpeed_->value() > 0)
                fadeSpeed_->setValue(o.fadeSpeed_->value());
            if (o.curveKnown_ && curveKnown_)
                curve_->setPoints(o.curve_->points());
            fadeEnabled(fading_->isChecked());
            if (o.filter_->value() >= 0)
                filter_->setValue(o.filter_->value());
            if (o.ranges_.count(QStringLiteral("temp"))) {
                RangeState &st = ranges_[QStringLiteral("temp")];
                st.from = o.ranges_.at(QStringLiteral("temp")).from;
                st.to = o.ranges_.at(QStringLiteral("temp")).to;
            }
        }
        kind_ = currentMode() ? currentMode()->kind : QString();
        sel_ = 0;
        fitCount();
        showRange();
        refresh();
        changed();
    }

private:
    QString title() const { return key_; }

    // --- aquasuite-style (RGBpx LED) parts ---

    // The header: effect name, output name, LED preview, Set here, copy and the effect menu.
    QWidget *buildHeader(QHBoxLayout *copyRow)
    {
        auto *header = new QFrame;
        header->setFrameShape(QFrame::StyledPanel);
        auto *hv = new QVBoxLayout(header);
        title_ = new QLabel;
        QFont tf = title_->font();
        tf.setPointSizeF(tf.pointSizeF() > 0 ? tf.pointSizeF() * 1.35 : 14);
        title_->setFont(tf);
        auto *sub = new QLabel(key_ == QLatin1String("d5pump")       ? QStringLiteral("Pump ring · D5 Next")
                               : key_ == QLatin1String("leakshield") ? QStringLiteral("RGBpx · LEAKSHIELD")
                                                                     : QStringLiteral("RGBpx LED · D5 Next"));
        sub->setForegroundRole(QPalette::PlaceholderText);
        gear_ = new QToolButton;
        gear_->setText(QStringLiteral("\u2699")); // gear
        QFont gf = gear_->font();
        gf.setPointSizeF(gf.pointSizeF() > 0 ? gf.pointSizeF() * 1.8 : 18);
        gear_->setFont(gf);
        gear_->setToolTip(QStringLiteral("Select LED mode"));
        gear_->setAutoRaise(true);
        connect(gear_, &QToolButton::clicked, this, [this] { openPicker(); });
        // The gear sits right after the mode's name, so it's clear it changes the mode.
        auto *nameRow = new QHBoxLayout;
        nameRow->setSpacing(4);
        nameRow->addWidget(title_);
        nameRow->addWidget(gear_, 0, Qt::AlignVCenter);
        nameRow->addStretch(1);
        auto *titles = new QVBoxLayout;
        titles->addLayout(nameRow);
        titles->addWidget(sub);
        own_->setText(QStringLiteral("Set here (CoolerControl's lighting setting is ignored)"));
        auto *row = new QHBoxLayout;
        row->addLayout(titles);
        row->addStretch(1);
        row->addLayout(copyRow);
        row->addSpacing(12);
        row->addWidget(own_);
        leds_ = new EffectStrip(30, 12);
        hv->addLayout(row);
        hv->addWidget(ccNote_, 0, Qt::AlignRight);
        hv->addWidget(leds_);
        mode_->hide(); // the gear menu and Data source choose the mode
        return header;
    }

    // The old "Data source +" menu (the color following a sensor through an on-device sensor
    // mode or a Blend) isn't offered: on the D5 Next an effect follows a data source through
    // its own settings ("Select data source"), as in aquasuite. Only an output already on such
    // a mode (e.g. chosen in CoolerControl) shows it, with x to go back to Single Color.
    void buildDataSource(QVBoxLayout *right)
    {
        auto *row = new QHBoxLayout;
        addSource_ = new QToolButton(this); // kept for fillMenus; never shown
        addSource_->hide();
        addSource_->setText(QStringLiteral("+"));
        addSource_->setToolTip(QStringLiteral("Make the color follow a sensor"));
        addSource_->setPopupMode(QToolButton::InstantPopup);
        addSource_->setMenu(new QMenu(addSource_));
        sourceName_ = new QLabel;
        removeSource_ = new QToolButton;
        removeSource_->setText(QStringLiteral("\u2715")); // x
        removeSource_->setToolTip(QStringLiteral("Remove the data source (back to Single Color)"));
        removeSource_->setAutoRaise(true);
        connect(removeSource_, &QToolButton::clicked, this, [this] { chooseMode(QStringLiteral("static")); });
        row->addWidget(sourceName_);
        row->addWidget(removeSource_);
        row->addStretch(1);
        right->addLayout(row);
        right->addWidget(source_);
    }

    // buildEffectControls adds the effect's own settings, like aquasuite's: the data source and
    // its controls (speed / brightness by data source, Attenuation), then the effect's colors
    // and sliders (built for each effect from its FxDef) and direction. They're decoded for
    // some effects only (ModeInfo::params); for the others a note says so.
    void buildEffectControls(QVBoxLayout *right)
    {
        effectBox_ = new QWidget;
        auto *grid = new QGridLayout(effectBox_);
        grid->setContentsMargins(0, 4, 0, 0);
        reverse_ = new ToggleSwitch(QStringLiteral("Reverse direction"));
        // "Control ... by data source": a switch, the source's range (0 % at From, 100 % at To)
        // and the live reading on a bar.
        auto bySource = [this](const QString &what, BySource &b) {
            b.on = new ToggleSwitch(QStringLiteral("Control %1 by data source").arg(what));
            b.from = new QSpinBox;
            b.to = new QSpinBox;
            for (QSpinBox *sb : {b.from, b.to}) {
                sb->setRange(-32768, 32767); // narrowed to the source's (fitSourceRanges)
                sb->setKeyboardTracking(false);
            }
            b.bar = new RangeBar;
            b.row = new QWidget;
            auto *h = new QHBoxLayout(b.row);
            h->setContentsMargins(24, 0, 0, 0);
            h->addWidget(new QLabel(QStringLiteral("0 % at")));
            h->addWidget(b.from);
            h->addWidget(new QLabel(QStringLiteral("100 % at")));
            h->addWidget(b.to);
            h->addWidget(b.bar, 1);
            connect(b.on, &QAbstractButton::toggled, this, [this] { effectEdited(); });
            for (QSpinBox *sb : {b.from, b.to})
                connect(sb, &QSpinBox::valueChanged, this, [this] { effectEdited(); });
        };
        bySource(QStringLiteral("speed"), speedBy_);
        bySource(QStringLiteral("brightness"), brightBy_);
        // Attenuation (aquasuite's "Filtering of fluctuating values"), folded like aquasuite's.
        attToggle_ = new QToolButton;
        attToggle_->setText(QStringLiteral("Attenuation"));
        attToggle_->setCheckable(true);
        attToggle_->setToolButtonStyle(Qt::ToolButtonTextBesideIcon);
        attToggle_->setArrowType(Qt::RightArrow);
        attToggle_->setAutoRaise(true);
        attBox_ = new QWidget;
        auto *ag = new QGridLayout(attBox_);
        ag->setContentsMargins(24, 0, 0, 0);
        ag->addWidget(new QLabel(QStringLiteral("Filtering of fluctuating values")), 0, 0, 1, 3);
        rising_ = new QSlider(Qt::Horizontal);
        falling_ = new QSlider(Qt::Horizontal);
        risingValue_ = new QLabel;
        fallingValue_ = new QLabel;
        int ar = 1;
        for (auto [sl, label, value] : {std::tuple{rising_, QStringLiteral("Rising values"), risingValue_},
                                        std::tuple{falling_, QStringLiteral("Falling values"), fallingValue_}}) {
            sl->setRange(1, 100);
            sl->setTickPosition(QSlider::TicksBelow);
            sl->setTickInterval(5);
            value->setMinimumWidth(QFontMetrics(value->font()).horizontalAdvance(QStringLiteral("100")) + 4);
            ag->addWidget(new QLabel(label), ar, 0);
            ag->addWidget(sl, ar, 1);
            ag->addWidget(value, ar++, 2);
            connect(sl, &QSlider::valueChanged, this, [this] { effectEdited(); });
        }
        ag->setColumnStretch(1, 1);
        attBox_->hide();
        connect(attToggle_, &QToolButton::toggled, this, [this](bool open) {
            attToggle_->setArrowType(open ? Qt::DownArrow : Qt::RightArrow);
            attBox_->setVisible(open);
        });
        // The data source both "by data source" controls follow.
        fxSource_ = new QComboBox(this); // the model; fxSourceBtn_ shows it as aquasuite does
        fxSource_->hide();
        fxSourceBtn_ = new QPushButton;
        fxSourceBtn_->setMinimumSize(170, 44);
        fxSourceBtn_->setStyleSheet(QStringLiteral(
            "QPushButton { text-align: left; padding: 4px 10px; border: 2px solid palette(highlight); border-radius: 6px; }"));
        fxSourceBtn_->setToolTip(QStringLiteral("Select data source"));
        connect(fxSourceBtn_, &QPushButton::clicked, this, [this] { openSourcePicker(); });
        fxSourceLabel_ = new QLabel(QStringLiteral("Data source"));
        connect(fxSource_, &QComboBox::currentIndexChanged, this, [this] {
            fxBuiltFor_ = QStringLiteral("\n"); // the limits show the new source's unit
            // aquasuite sets the new source's default range when one is chosen.
            if (const SourceInfo *src = fxSource()) {
                for (BySource *b : {&speedBy_, &brightBy_}) {
                    const QSignalBlocker b1(b->from), b2(b->to);
                    b->from->setValue(src->from);
                    b->to->setValue(src->to);
                }
            }
            fitSourceRanges();
            effectEdited();
        });
        // The effect's colors and sliders, rebuilt for each effect (buildFxSettings).
        fxSettings_ = new QWidget;
        new QGridLayout(fxSettings_);
        fxSettings_->layout()->setContentsMargins(0, 0, 0, 0);
        int r = 0;
        grid->addWidget(fxSourceLabel_, r, 0);
        grid->addWidget(fxSourceBtn_, r++, 1, 1, 2, Qt::AlignLeft);
        grid->addWidget(attToggle_, r++, 0, 1, 3, Qt::AlignLeft);
        grid->addWidget(attBox_, r++, 0, 1, 3);
        grid->addWidget(speedBy_.on, r++, 0, 1, 3);
        grid->addWidget(speedBy_.row, r++, 0, 1, 3);
        grid->addWidget(brightBy_.on, r++, 0, 1, 3);
        grid->addWidget(brightBy_.row, r++, 0, 1, 3);
        grid->addWidget(fxSettings_, r++, 0, 1, 3);
        grid->addWidget(reverse_, r++, 0, 1, 3);
        grid->setColumnStretch(1, 1);
        right->addWidget(effectBox_);
        effectNote_ = new QLabel(QStringLiteral("This effect's settings (speed, colors, direction, ...) aren't decoded "
                                                "yet, so it keeps aquasuite's."));
        effectNote_->setWordWrap(true);
        effectNote_->setForegroundRole(QPalette::PlaceholderText);
        right->addWidget(effectNote_);
        connect(reverse_, &QAbstractButton::toggled, this, [this] { effectEdited(); });
        setEffect(QJsonObject());
    }

    // buildRanges lays out Color switch's and Bar graph's ranges as aquasuite does: the bar's
    // ends (in the source's units) with + / − to add or remove a range, then a row per range
    // with its color, the limit it runs up to (the last runs to the bar's end) and, for Bar
    // graph, its Blink. Limits stay ascending (re-sorted when one is edited) and on the bar.
    int buildRanges(const ModeInfo &m, QGridLayout *grid, int r)
    {
        const QStringList list = fxListColors(m);
        const QList<int> lim = fxLimitValues(m, list.size() - 1);
        const auto range = fxRange(m);
        const SourceInfo *src = fxSource();
        const QString unit = src ? src->unit : QString();

        auto *bar = new QWidget;
        auto *bh = new QHBoxLayout(bar);
        bh->setContentsMargins(0, 0, 0, 0);
        auto *lo = new QSpinBox, *hi = new QSpinBox;
        const int srcMin = src ? src->min : 0, srcMax = src ? std::min(src->max, 32767) : 10000;
        lo->setRange(srcMin, range[1] - 1); // negative for Pressure
        lo->setValue(range[0]);
        lo->setToolTip(QStringLiteral("Bar start"));
        hi->setRange(range[0] + 1, std::max(srcMax, range[0] + 1));
        hi->setValue(range[1]);
        hi->setToolTip(QStringLiteral("Bar end"));
        auto ends = [this, lo, hi] {
            const ModeInfo *cm = currentMode();
            if (!cm || (lo->value() == fxRange(*cm)[0] && hi->value() == fxRange(*cm)[1]))
                return;
            QList<int> l = fxLimitValues(*cm, fxListColors(*cm).size() - 1);
            fxRange_ = {lo->value(), hi->value()};
            fxRangeSet_ = true;
            for (int &v : l) // keep the limits on the bar
                v = std::clamp(v, lo->value(), hi->value());
            fxLimits_ = l;
            fxBuiltFor_ = QStringLiteral("\n");
            effectEdited();
        };
        connect(lo, &QSpinBox::editingFinished, this, ends);
        connect(hi, &QSpinBox::editingFinished, this, ends);
        auto *add = new QToolButton;
        add->setText(QStringLiteral("+"));
        add->setToolTip(QStringLiteral("Add a range (a limit above the last one)"));
        add->setEnabled(list.size() < m.fx.listMax);
        connect(add, &QToolButton::clicked, this, [this] {
            const ModeInfo *cm = currentMode();
            if (!cm)
                return;
            QStringList l = fxListColors(*cm);
            l << l.last();
            fxLimits_ = fxLimitValues(*cm, l.size() - 1);
            setFxList(l);
        });
        auto *drop = new QToolButton;
        drop->setText(QStringLiteral("−"));
        drop->setToolTip(QStringLiteral("Remove the last range"));
        drop->setEnabled(list.size() > m.fx.listMin);
        connect(drop, &QToolButton::clicked, this, [this] {
            const ModeInfo *cm = currentMode();
            if (!cm)
                return;
            QStringList l = fxListColors(*cm);
            l.removeLast();
            fxLimits_ = fxLimitValues(*cm, l.size() - 1);
            setFxList(l);
        });
        bh->addWidget(lo);
        bh->addWidget(new QLabel(QStringLiteral("→")));
        bh->addWidget(hi);
        bh->addWidget(new QLabel(unit));
        bh->addSpacing(12);
        bh->addWidget(add);
        bh->addWidget(drop);
        bh->addStretch(1);
        grid->addWidget(new QLabel(QStringLiteral("Bar")), r, 0);
        grid->addWidget(bar, r++, 1, 1, 2);

        // Color gradient's colors are points, not ranges: the first at the bar's start, each
        // other at a limit ("Color 2 at 500 mbar").
        const bool points = m.name == QLatin1String("colorgradient");
        for (int i = 0; i < list.size(); i++) {
            const int li = points ? i - 1 : i; // the limit this row shows
            auto *row = new QWidget;
            auto *h = new QHBoxLayout(row);
            h->setContentsMargins(0, 0, 0, 0);
            auto *b = new QPushButton;
            b->setFixedSize(56, 24);
            addFxSwatch(b, QStringLiteral("list:%1").arg(i), list.at(i), QStringLiteral("Range %1").arg(i + 1));
            h->addWidget(b);
            h->addWidget(new QLabel(points ? QStringLiteral("at") : QStringLiteral("up to")));
            if (li >= 0 && li < lim.size()) {
                auto *sp = new QSpinBox;
                sp->setRange(range[0], range[1]);
                sp->setValue(lim.at(li));
                sp->setSuffix(unit.isEmpty() ? QString() : QStringLiteral(" ") + unit);
                sp->setToolTip(points ? QStringLiteral("Limit: where color %1 is").arg(i + 1)
                                      : QStringLiteral("Limit: where range %1 ends and %2 begins").arg(i + 1).arg(i + 2));
                connect(sp, &QSpinBox::editingFinished, this, [this, i = li, sp] {
                    const ModeInfo *cm = currentMode();
                    if (!cm)
                        return;
                    QList<int> l = fxLimitValues(*cm, fxListColors(*cm).size() - 1);
                    if (i >= l.size() || l.at(i) == sp->value())
                        return;
                    l[i] = sp->value();
                    std::sort(l.begin(), l.end());
                    fxLimits_ = l;
                    fxBuiltFor_ = QStringLiteral("\n"); // show them sorted
                    effectEdited();
                });
                h->addWidget(sp);
            } else {
                h->addWidget(new QLabel(points ? QStringLiteral("the bar's start") : QStringLiteral("the bar's end")));
            }
            if (i < m.fx.rangeSwitches.size()) {
                const QString key = m.fx.rangeSwitches.at(i);
                for (const FxSwitch &sw : m.fx.switches) {
                    if (sw.key != key)
                        continue;
                    auto *t = new ToggleSwitch(QStringLiteral("Blink"));
                    t->setChecked(fxSwitches_.contains(key) ? fxSwitches_.value(key).toBool() : sw.def);
                    connect(t, &QAbstractButton::toggled, this, [this, key](bool on) {
                        fxSwitches_.insert(key, on);
                        effectEdited();
                    });
                    h->addSpacing(12);
                    h->addWidget(t);
                }
            }
            h->addStretch(1);
            grid->addWidget(new QLabel((points ? QStringLiteral("Color %1") : QStringLiteral("Range %1")).arg(i + 1)), r, 0);
            grid->addWidget(row, r++, 1, 1, 2);
        }
        return r;
    }

    // buildFxSettings lays out the current effect's colors (a swatch button each) and sliders
    // (with their value), from fxValues_ / fxColors_ or the effect's defaults.
    void buildFxSettings()
    {
        const ModeInfo *m = currentMode();
        const QString name = m && m->params ? m->name : QString();
        if (name == fxBuiltFor_)
            return;
        fxBuiltFor_ = name;
        fxSwatchBtn_.clear();
        fitFxTarget(m);
        auto *grid = static_cast<QGridLayout *>(fxSettings_->layout());
        while (QLayoutItem *it = grid->takeAt(0)) {
            if (QWidget *w = it->widget()) { // later: this may run inside one of these widgets' clicks
                w->hide();
                w->deleteLater();
            }
            delete it;
        }
        fxRows_.clear();
        if (!m || !m->params)
            return;
        int r = 0;
        // "Color 1", "Color 2", ... share one "Colors" row, side by side, as in aquasuite;
        // other fixed colors (Background, Peak, ...) get a row each.
        static const QRegularExpression numbered(QStringLiteral("^Color \\d+$"));
        QHBoxLayout *colorsRow = nullptr;
        auto addColor = [&](const FxColor &c) {
            auto *b = new QPushButton;
            b->setFixedSize(56, 24);
            addFxSwatch(b, QStringLiteral("key:") + c.key, fxColors_.value(c.key).toString(c.def), c.label);
            if (numbered.match(c.label).hasMatch()) {
                if (!colorsRow) {
                    auto *w = new QWidget;
                    colorsRow = new QHBoxLayout(w);
                    colorsRow->setContentsMargins(0, 0, 0, 0);
                    colorsRow->setSpacing(6);
                    colorsRow->addStretch(1);
                    grid->addWidget(new QLabel(QStringLiteral("Colors")), r, 0);
                    grid->addWidget(w, r++, 1, 1, 2);
                }
                colorsRow->insertWidget(colorsRow->count() - 1, b);
                fxRows_[c.key] = {b}; // hidden while the switch it needs is off
                return;
            }
            colorsRow = nullptr; // a later "Color N" starts its own row
            auto *cl = new QLabel(c.label);
            grid->addWidget(cl, r, 0);
            grid->addWidget(b, r++, 1, Qt::AlignLeft);
            fxRows_[c.key] = {cl, b}; // hidden while the switch it needs is off
        };
        // Background comes first, as in aquasuite (Wave: Background, then Colors).
        for (const FxColor &c : m->fx.colors)
            if (c.key == QLatin1String("background"))
                addColor(c);
        if (!m->fx.listLabel.isEmpty() && !m->fx.limitsLabel.isEmpty())
            r = buildRanges(*m, grid, r);
        else if (!m->fx.listLabel.isEmpty()) {
            // The color list: a swatch per color (click to change), + to add one, − to drop the last.
            auto *row = new QWidget;
            auto *h = new QHBoxLayout(row);
            h->setContentsMargins(0, 0, 0, 0);
            const QStringList list = fxListColors(*m);
            for (int i = 0; i < list.size(); i++) {
                auto *b = new QPushButton;
                b->setFixedSize(40, 24);
                addFxSwatch(b, QStringLiteral("list:%1").arg(i), list.at(i),
                            QStringLiteral("%1 %2").arg(m->fx.listLabel).arg(i + 1));
                h->addWidget(b);
            }
            auto *add = new QToolButton;
            add->setText(QStringLiteral("+"));
            add->setToolTip(QStringLiteral("Add a color"));
            add->setEnabled(list.size() < m->fx.listMax);
            connect(add, &QToolButton::clicked, this, [this] {
                const ModeInfo *cm = currentMode();
                if (!cm)
                    return;
                QStringList l = fxListColors(*cm);
                l << l.last();
                fxLimits_ = fxLimitValues(*cm, l.size() - 1); // a new limit above the last one
                setFxList(l);
            });
            auto *drop = new QToolButton;
            drop->setText(QStringLiteral("\u2212"));
            drop->setToolTip(QStringLiteral("Remove the last color"));
            drop->setEnabled(list.size() > m->fx.listMin);
            connect(drop, &QToolButton::clicked, this, [this] {
                const ModeInfo *cm = currentMode();
                if (!cm)
                    return;
                QStringList l = fxListColors(*cm);
                l.removeLast();
                fxLimits_ = fxLimitValues(*cm, l.size() - 1);
                setFxList(l);
            });
            h->addWidget(add);
            h->addWidget(drop);
            h->addStretch(1);
            grid->addWidget(new QLabel(m->fx.listLabel), r, 0);
            grid->addWidget(row, r++, 1, 1, 2);
        }
        for (const FxColor &c : m->fx.colors)
            if (c.key != QLatin1String("background"))
                addColor(c);
        for (const FxSetting &st : m->fx.settings) {
            auto *sl = new QSlider(Qt::Horizontal);
            sl->setRange(st.min, st.max);
            sl->setTickPosition(QSlider::TicksBelow);
            sl->setTickInterval(5);
            sl->setValue(fxValues_.value(st.key).toInt(st.def));
            auto *value = new QLabel(QString::number(sl->value()));
            value->setMinimumWidth(QFontMetrics(value->font()).horizontalAdvance(QStringLiteral("100")) + 4);
            auto *label = new QLabel(st.label);
            const QString key = st.key;
            connect(sl, &QSlider::valueChanged, this, [this, key, value](int v) {
                fxValues_.insert(key, v);
                value->setText(QString::number(v));
                effectEdited();
            });
            grid->addWidget(label, r, 0);
            grid->addWidget(sl, r, 1);
            grid->addWidget(value, r++, 2);
            fxRows_[st.key] = {label, sl, value}; // hidden while a data-source switch takes it over
        }
        for (const FxSwitch &sw : m->fx.switches) {
            if (m->fx.rangeSwitches.contains(sw.key))
                continue; // on its range's row (buildRanges)
            if (m->fx.reverse && sw.key == m->fx.reverseBefore) {
                // Reverse direction in aquasuite's place among the switches: a stand-in for
                // reverse_ (hidden for this effect), which holds the value.
                auto *rv = new ToggleSwitch(reverse_->text());
                rv->setChecked(reverse_->isChecked());
                connect(rv, &QAbstractButton::toggled, this, [this](bool on) { reverse_->setChecked(on); });
                grid->addWidget(rv, r++, 0, 1, 3);
            }
            auto *t = new ToggleSwitch(sw.label);
            t->setChecked(fxSwitches_.contains(sw.key) ? fxSwitches_.value(sw.key).toBool() : sw.def);
            const QString key = sw.key;
            connect(t, &QAbstractButton::toggled, this, [this, key](bool on) {
                fxSwitches_.insert(key, on);
                effectEdited();
            });
            grid->addWidget(t, r++, 0, 1, 3);
        }
        grid->setColumnStretch(1, 1);
    }

    // setEffect shows effect settings ("effect" of the output's lighting); missing ones show
    // aquasuite's defaults.
    void setEffect(const QJsonObject &e)
    {
        if (!effectBox_)
            return;
        const QSignalBlocker b3(reverse_), b4(speedBy_.on), b5(speedBy_.from), b6(speedBy_.to), b7(brightBy_.on),
            b8(brightBy_.from), b9(brightBy_.to), b10(rising_), b11(falling_);
        fxValues_ = e.value(QStringLiteral("values")).toObject();
        fxColors_ = e.value(QStringLiteral("colors")).toObject();
        fxSwitches_ = e.value(QStringLiteral("switches")).toObject();
        fxList_ = QStringList();
        for (const QJsonValue &v : e.value(QStringLiteral("color_list")).toArray())
            fxList_ << v.toString();
        fxLimits_.clear();
        for (const QJsonValue &v : e.value(QStringLiteral("limits")).toArray())
            fxLimits_ << v.toInt();
        const QJsonArray lr = e.value(QStringLiteral("limit_range")).toArray();
        fxRangeSet_ = lr.size() == 2;
        if (fxRangeSet_)
            fxRange_ = {lr.at(0).toInt(), lr.at(1).toInt()};
        fxBuiltFor_ = QStringLiteral("\n"); // rebuild with these values
        rising_->setValue(e.value(QStringLiteral("rising")).toInt(10)); // aquasuite's defaults
        falling_->setValue(e.value(QStringLiteral("falling")).toInt(15));
        reverse_->setChecked(e.value(QStringLiteral("reverse")).toBool());
        auto load = [&](const QString &k, BySource &b) {
            const QJsonArray r = e.value(k).toArray();
            b.on->setChecked(r.size() == 2);
            b.from->setValue(r.size() == 2 ? r.at(0).toInt() : 20); // aquasuite's water temperature default
            b.to->setValue(r.size() == 2 ? r.at(1).toInt() : 70);
        };
        load(QStringLiteral("control1_by"), speedBy_);
        load(QStringLiteral("control2_by"), brightBy_);
        fxSourceName_ = e.value(QStringLiteral("source")).toString(QStringLiteral("water"));
        selectFxSource();
        hasEffect_ = !e.isEmpty();
        fitEffect();
    }

    // effectJson is the effect settings as shown, for "effect" in the output's lighting: all of
    // them for modes with settings (only the current effect's sliders and colors), Attenuation
    // only for the sensor modes.
    QJsonObject effectJson(bool all) const
    {
        QJsonObject e{{QStringLiteral("rising"), rising_->value()}, {QStringLiteral("falling"), falling_->value()}};
        const ModeInfo *m = currentMode();
        if (!all || !m)
            return e;
        QJsonObject values, colors;
        for (const FxSetting &st : m->fx.settings)
            values.insert(st.key, fxValues_.value(st.key).toInt(st.def));
        for (const FxColor &c : m->fx.colors)
            colors.insert(c.key, fxColors_.value(c.key).toString(c.def));
        if (!values.isEmpty())
            e.insert(QStringLiteral("values"), values);
        if (!colors.isEmpty())
            e.insert(QStringLiteral("colors"), colors);
        QJsonObject switches;
        for (const FxSwitch &sw : m->fx.switches)
            switches.insert(sw.key, fxSwitches_.contains(sw.key) ? fxSwitches_.value(sw.key).toBool() : sw.def);
        if (!switches.isEmpty())
            e.insert(QStringLiteral("switches"), switches);
        if (!m->fx.listLabel.isEmpty())
            e.insert(QStringLiteral("color_list"), QJsonArray::fromStringList(fxListColors(*m)));
        if (!m->fx.listLabel.isEmpty() && !m->fx.limitsLabel.isEmpty()) {
            QJsonArray lim;
            for (int v : fxLimitValues(*m, fxListColors(*m).size() - 1))
                lim.append(v);
            e.insert(QStringLiteral("limits"), lim);
            const auto range = fxRange(*m);
            e.insert(QStringLiteral("limit_range"), QJsonArray{range[0], range[1]});
        }
        if (reverse_->isChecked() && m->fx.reverse)
            e.insert(QStringLiteral("reverse"), true);
        if (!m->fx.dataSource)
            return e;
        if (speedBy_.on->isChecked())
            e.insert(QStringLiteral("control1_by"), QJsonArray{speedBy_.from->value(), speedBy_.to->value()});
        if (brightBy_.on->isChecked() && !m->fx.controls[1].isEmpty())
            e.insert(QStringLiteral("control2_by"), QJsonArray{brightBy_.from->value(), brightBy_.to->value()});
        if (const SourceInfo *src = fxSource(); src && src->name != QLatin1String("water"))
            e.insert(QStringLiteral("source"), src->name);
        return e;
    }

public:
    // setSources lists the data sources the effect settings can follow.
    void setSources(const std::vector<SourceInfo> &sources)
    {
        sources_ = sources;
        if (!fxSource_)
            return;
        {
            const QSignalBlocker b(fxSource_);
            fxSource_->clear();
            for (const SourceInfo &src : sources_)
                fxSource_->addItem(src.label, src.name);
        }
        selectFxSource();
        updateSourceButton();
        fitEffect();
    }

private:
    // sourceTitle is aquasuite's name for a data source on its "Select data source" tiles.
    static QString sourceTitle(const SourceInfo &src)
    {
        if (src.name == QLatin1String("water"))
            return QStringLiteral("Water Temp.");
        if (src.name.startsWith(QLatin1String("fan")))
            return QStringLiteral("Fan");
        if (src.name.startsWith(QLatin1String("pump")))
            return QStringLiteral("Pump");
        return src.label;
    }

    // sourceReading is a source's current reading as aquasuite shows it ("22.5 °C", or "- - -").
    QString sourceReading(const QString &name, const QString &unit) const
    {
        const QJsonValue v = readings_.value(name).toObject().value(QStringLiteral("value"));
        if (!v.isDouble())
            return QStringLiteral("- - -");
        const int places = unit == QLatin1String("rpm") ? 0 : 1;
        return QStringLiteral("%1 %2").arg(v.toDouble(), 0, 'f', places).arg(unit);
    }

    // updateSourceButton shows the chosen source as a tile: its name and reading.
    void updateSourceButton()
    {
        if (!fxSourceBtn_)
            return;
        if (const SourceInfo *src = fxSource())
            fxSourceBtn_->setText(sourceTitle(*src) + QLatin1Char('\n') + sourceReading(src->name, src->unit));
        else
            fxSourceBtn_->setText(QStringLiteral("Select data source"));
    }

    // openSourcePicker is aquasuite's "Select data source" panel: a tile per source, two
    // across, in aquasuite's order (the D5 Next's IDs), with each one's reading. Software
    // sensors 1-8 come between Flow and Fan; they're shown grayed out until aquapx feeds them.
    void openSourcePicker()
    {
        auto *pop = new QFrame(this, Qt::Popup);
        pop->setAttribute(Qt::WA_DeleteOnClose);
        pop->setFrameShape(QFrame::StyledPanel);
        auto *v = new QVBoxLayout(pop);
        auto *title = new QLabel(QStringLiteral("Select data source"));
        QFont tf = title->font();
        tf.setPointSizeF(tf.pointSizeF() > 0 ? tf.pointSizeF() * 1.4 : 14);
        title->setFont(tf);
        v->addWidget(title);
        auto *g = new QGridLayout;
        g->setSpacing(8);
        v->addLayout(g);
        const QString cur = fxSource_->currentData().toString();
        const bool d5 = std::any_of(sources_.begin(), sources_.end(),
                                    [](const SourceInfo &s) { return s.name == QLatin1String("flow"); });
        int i = 0;
        auto tile = [&](const QString &text, const QString &name, const QString &tip) {
            auto *b = new QPushButton(text);
            b->setMinimumSize(170, 48);
            b->setCheckable(true);
            b->setChecked(!name.isEmpty() && name == cur);
            // The chosen source stands out: highlight border and tint, as aquasuite marks it.
            b->setStyleSheet(QStringLiteral(
                "QPushButton { text-align: left; padding: 4px 10px; border: 1px solid palette(mid); border-radius: 6px; }"
                "QPushButton:hover { border-color: palette(highlight); }"
                "QPushButton:checked { border: 2px solid palette(highlight); background: palette(highlight);"
                " color: palette(highlighted-text); }"
                "QPushButton:disabled { color: palette(mid); }"));
            b->setToolTip(name == cur ? tip + QStringLiteral(" (selected)") : tip);
            if (name.isEmpty())
                b->setEnabled(false);
            else
                connect(b, &QPushButton::clicked, pop, [this, pop, name] {
                    const int k = fxSource_->findData(name);
                    if (k >= 0)
                        fxSource_->setCurrentIndex(k); // sets the default range, saves
                    updateSourceButton();
                    pop->close();
                });
            g->addWidget(b, i / 2, i % 2);
            i++;
        };
        for (const SourceInfo &src : sources_) {
            if (d5 && src.name.startsWith(QLatin1String("fanspeed")))
                for (int n = 1; n <= 8; n++)
                    tile(QStringLiteral("Soft. Sensor %1\n- - -").arg(n), QString(),
                         QStringLiteral("Software sensor %1: aquasuite fills it from the PC; aquapx doesn't feed it yet").arg(n));
            tile(sourceTitle(src) + QLatin1Char('\n') + sourceReading(src.name, src.unit), src.name, src.label);
        }
        pop->adjustSize();
        QPoint at = fxSourceBtn_->mapToGlobal(QPoint(0, fxSourceBtn_->height()));
        pop->move(at);
        pop->show();
    }

    void selectFxSource()
    {
        if (!fxSource_)
            return;
        const QSignalBlocker b(fxSource_);
        const int i = fxSource_->findData(fxSourceName_);
        fxSource_->setCurrentIndex(i >= 0 ? i : 0);
        fitSourceRanges();
    }

    // fitSourceRanges bounds the data-source range boxes to what the source allows (negative
    // for Pressure).
    void fitSourceRanges()
    {
        const SourceInfo *src = fxSource();
        const int lo = src ? src->min : 0, hi = src ? std::min(src->max, 32767) : 10000;
        for (BySource *b : {&speedBy_, &brightBy_})
            for (QSpinBox *sb : {b->from, b->to})
                if (sb) {
                    const QSignalBlocker bl(sb);
                    sb->setRange(lo, hi);
                }
    }

    const SourceInfo *fxSource() const
    {
        const QString name = fxSource_ ? fxSource_->currentData().toString() : QString();
        for (const SourceInfo &src : sources_)
            if (src.name == name)
                return &src;
        return nullptr;
    }

    // fxListColors is the color list as set here, or the effect's default.
    // The color picker (wheel, R / G / B, hex, brightness, swatches) edits one of the effect's
    // colors while the effect has them: the box clicked under its settings (outlined), the
    // first of its list by default. fxTarget_ is "list:<i>" or "key:<color key>"; empty = the
    // output's own color (CoolerControl's, which these effects don't show: theirs come from
    // their own colors).

    // fitFxTarget picks the edited color for effect m: kept while it still exists in the same
    // effect, otherwise its list's first color or its first fixed color.
    void fitFxTarget(const ModeInfo *m)
    {
        if (!m || !m->params || (m->fx.listLabel.isEmpty() && m->fx.colors.empty())) {
            fxTarget_.clear();
            fxTargetMode_.clear();
            return;
        }
        if (fxTargetMode_ == m->name && !fxTarget_.isEmpty()) {
            if (fxTarget_.startsWith(QLatin1String("list:")) && fxTarget_.mid(5).toInt() >= fxListColors(*m).size())
                fxTarget_ = QStringLiteral("list:%1").arg(fxListColors(*m).size() - 1);
            return;
        }
        fxTargetMode_ = m->name;
        fxTarget_ = !m->fx.listLabel.isEmpty() ? QStringLiteral("list:0") : QStringLiteral("key:") + m->fx.colors.front().key;
    }

    bool fxLinked() const
    {
        const ModeInfo *m = currentMode();
        return m && m->params && !fxTarget_.isEmpty() && fxTargetMode_ == m->name;
    }

    QColor fxTargetColor() const
    {
        const ModeInfo *m = currentMode();
        if (fxTarget_.startsWith(QLatin1String("list:")))
            return QColor(fxListColors(*m).value(fxTarget_.mid(5).toInt()));
        const QString key = fxTarget_.mid(4);
        for (const FxColor &c : m->fx.colors)
            if (c.key == key)
                return QColor(fxColors_.value(key).toString(c.def));
        return col_[sel_];
    }

    // pickerColor is the color the picker shows and edits.
    QColor pickerColor() const { return fxLinked() ? fxTargetColor() : col_[sel_]; }

    static void paintFxSwatch(QPushButton *b, const QString &hex, bool selected)
    {
        b->setProperty("fxhex", hex);
        b->setStyleSheet(selected ? QStringLiteral("QPushButton { background: %1; border: 3px solid palette(highlight); border-radius: 4px; }").arg(hex)
                                  : QStringLiteral("QPushButton { background: %1; border: 1px solid palette(mid); border-radius: 4px; }").arg(hex));
    }

    // addFxSwatch makes b one of the effect's color boxes: clicking it lets the picker edit it.
    void addFxSwatch(QPushButton *b, const QString &target, const QString &hex, const QString &label)
    {
        fxSwatchBtn_[target] = b;
        fxSwatchLabel_[target] = label;
        paintFxSwatch(b, hex, target == fxTarget_);
        b->setToolTip(label + QStringLiteral(": click to edit it with the color picker"));
        connect(b, &QPushButton::clicked, this, [this, target] {
            fxTarget_ = target;
            for (auto &[t, btn] : fxSwatchBtn_)
                paintFxSwatch(btn, btn->property("fxhex").toString(), t == fxTarget_);
            refresh();
        });
    }

    // setFxTargetColor writes c into the edited effect color.
    void setFxTargetColor(const QColor &c)
    {
        const ModeInfo *m = currentMode();
        const QString hex = c.name(QColor::HexRgb);
        if (fxTarget_.startsWith(QLatin1String("list:"))) {
            QStringList l = fxListColors(*m);
            const int i = fxTarget_.mid(5).toInt();
            if (i < 0 || i >= l.size())
                return;
            l[i] = hex;
            fxList_ = l;
        } else {
            fxColors_.insert(fxTarget_.mid(4), hex);
        }
        if (auto it = fxSwatchBtn_.find(fxTarget_); it != fxSwatchBtn_.end())
            paintFxSwatch(it->second, hex, true);
        effectEdited();
    }

    QStringList fxListColors(const ModeInfo &m) const
    {
        QStringList l = fxList_.isEmpty() ? m.fx.listDefault : fxList_;
        if (l.isEmpty())
            l << QStringLiteral("#ff0000");
        while (l.size() > std::max(m.fx.listMax, 1))
            l.removeLast();
        return l;
    }

    // fxRange is the bar Color switch's limits lie on, as set here or the default.
    std::array<int, 2> fxRange(const ModeInfo &m) const
    {
        return fxRangeSet_ ? fxRange_ : std::array<int, 2>{m.fx.rangeDefault[0], m.fx.rangeDefault[1]};
    }

    // fxLimitValues is Color switch's n limits as set here (or the default), cut or extended
    // (each new one 10 above the last, up to the bar's end) to n, ascending.
    QList<int> fxLimitValues(const ModeInfo &m, int n) const
    {
        const auto range = fxRange(m);
        QList<int> l = fxLimits_.isEmpty() ? m.fx.limitsDefault : fxLimits_;
        while (l.size() > std::max(n, 0))
            l.removeLast();
        while (l.size() < n)
            l << std::min(range[1], (l.isEmpty() ? range[0] + 15 : l.last()) + 10);
        for (int &v : l)
            v = std::clamp(v, range[0], range[1]);
        std::sort(l.begin(), l.end());
        return l;
    }

    // setFxList changes the color list and rebuilds its row.
    void setFxList(const QStringList &l)
    {
        fxList_ = l;
        fxBuiltFor_ = QStringLiteral("\n"); // rebuild with the new swatches
        effectEdited();
    }

    void effectEdited()
    {
        hasEffect_ = true;
        fitEffect();
        changed();
    }

    // fitEffect shows the effect settings for modes that have them (the note otherwise): the
    // data-source parts for effects with a data source, the speed slider only while the speed
    // doesn't follow it, and the readings.
    void fitEffect()
    {
        if (!effectBox_)
            return;
        const ModeInfo *m = currentMode();
        const bool params = m && m->params;
        const bool ds = params && m->fx.dataSource;
        buildFxSettings();
        effectBox_->setVisible(params || (m && m->attenuation));
        fxSettings_->setVisible(params);
        reverse_->setVisible(params && m->fx.reverse && m->fx.reverseBefore.isEmpty());
        // Some effects (Flame) have only the first data-source switch.
        const bool ds2 = ds && !m->fx.controls[1].isEmpty();
        speedBy_.on->setVisible(ds);
        brightBy_.on->setVisible(ds2);
        if (ds) { // the switches are worded as aquasuite words them for this effect
            speedBy_.on->setText(QStringLiteral("Control %1 by data source").arg(m->fx.controls[0]));
            brightBy_.on->setText(QStringLiteral("Control %1 by data source").arg(m->fx.controls[1]));
        }
        // Attenuation filters the data source: for effects with one and the sensor modes.
        for (QWidget *w : std::initializer_list<QWidget *>{attToggle_})
            w->setVisible(ds || (m && m->attenuation && !params));
        if (!attToggle_->isVisible())
            attBox_->hide();
        else
            attBox_->setVisible(attToggle_->isChecked());
        risingValue_->setText(QString::number(rising_->value()));
        fallingValue_->setText(QString::number(falling_->value()));
        effectNote_->setVisible(m && m->kind.isEmpty() && !params && m->name != QLatin1String("off") &&
                                m->name != QLatin1String("static") && m->name != QLatin1String("status"));
        effectBox_->setEnabled(own_->isChecked());
        // A slider a data-source switch takes over (same key, e.g. speed) is hidden while it's on.
        for (const auto &[key, row] : fxRows_) {
            const bool taken = ds && ((m->fx.controls[0] == key && speedBy_.on->isChecked()) ||
                                      (ds2 && m->fx.controls[1] == key && brightBy_.on->isChecked()));
            // ... and one that needs a switch (Bar graph's peak color and hold time) while it's off.
            const QString need = m ? m->fx.needs.value(key) : QString();
            bool needOn = true;
            if (!need.isEmpty())
                for (const FxSwitch &sw : m->fx.switches)
                    if (sw.key == need)
                        needOn = fxSwitches_.contains(need) ? fxSwitches_.value(need).toBool() : sw.def;
            for (QWidget *w : row)
                w->setVisible(!taken && needOn);
        }
        speedBy_.row->setVisible(ds && speedBy_.on->isChecked());
        brightBy_.row->setVisible(ds2 && brightBy_.on->isChecked());
        fxSourceBtn_->setVisible(ds && !sources_.empty());
        fxSourceLabel_->setVisible(ds && !sources_.empty());
        updateSourceButton();
        const SourceInfo *src = fxSource();
        const QString name = src ? src->name : QStringLiteral("water");
        const QString unit = src ? src->unit : QStringLiteral("°C");
        const QJsonValue v = readings_.value(name).toObject().value(QStringLiteral("value"));
        for (BySource *b : {&speedBy_, &brightBy_}) {
            for (QSpinBox *sb : {b->from, b->to})
                sb->setSuffix(QLatin1Char(' ') + unit);
            b->bar->setRange(b->from->value(), b->to->value());
            b->bar->setReading(v.isDouble() ? std::optional<double>(v.toDouble()) : std::nullopt, unit);
        }
    }

    // The bar under the panel: Strips on/off and the D5 Next's brightness.
    QWidget *buildStripBar()
    {
        auto *bar = new QFrame;
        bar->setFrameShape(QFrame::StyledPanel);
        auto *g = new QGridLayout(bar);
        stripsOn_ = new ToggleSwitch(QStringLiteral("Strips"));
        stripsOn_->setChecked(true);
        brightSlider_ = new QSlider(Qt::Horizontal);
        brightSlider_->setRange(0, 100);
        brightSlider_->setTickPosition(QSlider::TicksBelow);
        brightSlider_->setTickInterval(5);
        brightValue_ = new QLabel(QStringLiteral("100 %"));
        brightValue_->setMinimumWidth(44);
        brightReset_ = new QPushButton(d5_ ? QStringLiteral("Let CoolerControl set it") : QStringLiteral("Leave it unset"));
        brightReset_->setToolTip(d5_ ? QStringLiteral("Hand the brightness back to CoolerControl's D5 Next Brightness channel")
                                     : QStringLiteral("Stop setting the LEAKSHIELD's brightness from here (it keeps its current value)"));
        auto *note = new QLabel(d5_ ? QStringLiteral("The D5 Next's brightness: it dims the pump ring and the RGBpx LED. Setting "
                                                     "it here overrides CoolerControl's D5 Next Brightness channel.")
                                    : QStringLiteral("The LEAKSHIELD's brightness, as in aquasuite under its effect."));
        note->setWordWrap(true);
        note->setForegroundRole(QPalette::PlaceholderText);
        // aquasuite's Strips switch: all the D5 Next's LEDs (the pump ring goes dark, the RGBpx
        // header shows its fallback color), independent of "Set mode and colors here".
        stripsOn_->setToolTip(d5_ ? QStringLiteral("Off turns off the D5 Next's LEDs: the pump ring and the RGBpx header")
                                  : QStringLiteral("Off turns off the LEAKSHIELD's LEDs, keeping the effect and colors"));
        g->addWidget(stripsOn_, 0, 0, 1, 3);
        g->addWidget(new QLabel(QStringLiteral("Brightness")), 1, 0);
        g->addWidget(brightValue_, 1, 1);
        g->addWidget(brightSlider_, 1, 2);
        g->addWidget(brightReset_, 1, 3);
        g->addWidget(note, 2, 0, 1, 4);
        g->setColumnStretch(2, 1);

        connect(stripsOn_, &QAbstractButton::toggled, this, [this] {
            stripsOwned_ = true; // set here from now on (the LEAKSHIELD's; the D5 Next's always is)
            refresh();
            stripBarChanged();
        });
        connect(brightSlider_, &QSlider::valueChanged, this, [this](int v) {
            brightValue_->setText(QStringLiteral("%1 %").arg(v));
            if (!loadingBright_) {
                brightOwned_ = true;
                brightReset_->setVisible(true);
                stripBarChanged();
            }
        });
        connect(brightReset_, &QPushButton::clicked, this, [this] {
            brightOwned_ = false;
            brightReset_->setVisible(false);
            stripBarChanged();
        });
        brightReset_->setVisible(false);
        return bar;
    }

    void stripBarChanged()
    {
        if (onStripBar)
            onStripBar();
        changed();
    }

public:
    bool hasStripBar() const { return stripsOn_ != nullptr; }

    // mirrorStripBar shows o's Strips switch and brightness (the other D5 Next tab's).
    void mirrorStripBar(const LightingPanel &o)
    {
        if (!stripsOn_ || !o.stripsOn_ || o.stripsKey_ != stripsKey_) // the same device's bar only
            return;
        {
            const QSignalBlocker b(stripsOn_);
            stripsOn_->setChecked(o.stripsOn_->isChecked());
        }
        brightOwned_ = o.brightOwned_;
        brightReset_->setVisible(brightOwned_);
        setBrightnessShown(o.brightSlider_->value());
        refresh();
    }

private:

    void setBrightnessShown(int pct)
    {
        loadingBright_ = true;
        brightSlider_->setValue(pct);
        brightValue_->setText(QStringLiteral("%1 %").arg(pct));
        loadingBright_ = false;
    }

    void chooseMode(const QString &name)
    {
        const int i = mode_->findData(name);
        if (i >= 0 && i != mode_->currentIndex())
            mode_->setCurrentIndex(i); // its handler refreshes and reports the change
    }

    // openPicker shows the "Select LED mode" list and switches to the mode chosen there. On the
    // RGBpx LED panel it lists the effects (sensors and Blend are under Data source, Off is the
    // Strips switch); elsewhere every mode, grouped.
    void openPicker()
    {
        std::vector<PickerMode> list;
        QString lastSection;
        for (const ModeInfo &m : modes_) {
            const bool sensor = m.kind == QLatin1String("sensor"), blend = m.kind == QLatin1String("blend");
            // aquasuite's effects only (the D5 Next and LEAKSHIELD no longer offer sensor or
            // Blend modes; Off is the Strips switch).
            if (aq_ && (sensor || blend || m.name == QLatin1String("off")))
                continue;
            QString section = sensor ? QStringLiteral("Follow a sensor on the device")
                                     : blend ? QStringLiteral("Blend (computed by the plugin)") : QStringLiteral("Effects");
            PickerMode pm{m.name, m.label, m.desc, section == lastSection || aq_ ? QString() : section};
            lastSection = section;
            list.push_back(pm);
        }
        bool first = true;
        for (const ModeInfo &m : unavailable_) {
            PickerMode pm{m.name, m.label, m.desc, first ? QStringLiteral("Need aquasuite on Windows") : QString()};
            pm.available = false;
            pm.unavailableWhy = m.desc + QStringLiteral(" \u2013 needs sound or screen data from aquasuite");
            list.push_back(pm);
            first = false;
        }
        // "Select LED mode - Pump" / "- RGBpx" / "- LEAKSHIELD"
        const QString which = key_ == QLatin1String("d5pump")    ? QStringLiteral("Pump")
                              : key_ == QLatin1String("d5rgbpx") ? QStringLiteral("RGBpx")
                              : key_ == QLatin1String("leakshield") ? QStringLiteral("LEAKSHIELD")
                                                                    : title();
        ModePicker dlg(which, list, mode_->currentData().toString(), this);
        if (dlg.exec() == QDialog::Accepted && dlg.chosen() != mode_->currentData().toString()) {
            if (!own_->isChecked())
                own_->setChecked(true); // choosing a mode here sets it here
            chooseMode(dlg.chosen());
        }
    }

    // updateStrip shows the chosen mode on an LED row: the effect animated in the chosen color,
    // or, for modes with several colors (gradients, Blend), those colors spread along it.
    void updateStrip(EffectStrip *s) const
    {
        if (!s)
            return;
        const ModeInfo *m = currentMode();
        if (!m || (stripsOn_ && !stripsOn_->isChecked())) {
            s->setStatic({});
            return;
        }
        const int n = colorCount();
        if (n >= 2) {
            s->setStatic(ledColors());
            return;
        }
        s->setEffect(m->name, n == 1 ? col_[0] : fx::demoColor(m->name));
    }

    // fillMenus lists the sources in the Data source menu.
    void fillMenus()
    {
        if (!aq_)
            return;
        QMenu *sources = addSource_->menu();
        sources->clear();
        const QString cur = mode_->currentData().toString();
        bool sensorHeader = false, blendHeader = false;
        for (const ModeInfo &m : modes_) {
            if (m.kind.isEmpty())
                continue; // effects are in the gear's list; Off is the Strips switch
            QMenu *menu = sources;
            if (m.kind == QLatin1String("sensor")) {
                if (!sensorHeader)
                    sources->addSection(QStringLiteral("On the D5 Next"));
                sensorHeader = true;
                menu = sources;
            } else if (m.kind == QLatin1String("blend")) {
                if (!blendHeader)
                    sources->addSection(QStringLiteral("Blend (computed by the plugin)"));
                blendHeader = true;
                menu = sources;
            }
            QAction *a = menu->addAction(m.label);
            a->setCheckable(true);
            a->setChecked(m.name == cur);
            const QString name = m.name;
            connect(a, &QAction::triggered, this, [this, name] { chooseMode(name); });
        }
    }

    // ledColors approximates the effect on the LED row.
    std::vector<QColor> ledColors() const
    {
        std::vector<QColor> out(kStripLeds, QColor(60, 60, 60));
        const int n = colorCount();
        if (stripsOn_ && !stripsOn_->isChecked())
            return out;
        const QString m = mode_->currentData().toString();
        const int count = kStripLeds;
        if (m.contains(QLatin1String("rainbow"))) {
            for (int i = 0; i < count; i++)
                out[i] = QColor::fromHsvF(double(i) / count, 1, 1);
        } else if (m == QLatin1String("flame")) {
            for (int i = 0; i < count; i++)
                out[i] = QColor::fromHsvF(0.02 + 0.1 * (i % 7) / 7.0, 1, 0.6 + 0.4 * ((i * 37) % 10) / 10.0);
        } else if (m == QLatin1String("colorswitch") || m == QLatin1String("bargraph") || m.endsWith(QLatin1String("-bar"))) {
            for (int i = 0; i < count; i++)
                out[i] = i < count * 2 / 3 ? QColor::fromHsvF(0.33 - 0.33 * i / count, 1, 1) : QColor(60, 60, 60);
        } else if (n >= 2) {
            for (int i = 0; i < count; i++) {
                const double t = double(i) / (count - 1) * (n - 1);
                const int k = std::min(int(t), n - 2);
                const double f = t - k;
                const QColor &a = col_[k], &b = col_[k + 1];
                out[i] = QColor::fromRgbF(a.redF() + (b.redF() - a.redF()) * f, a.greenF() + (b.greenF() - a.greenF()) * f,
                                          a.blueF() + (b.blueF() - a.blueF()) * f);
            }
        } else if (n == 1) {
            out.assign(count, col_[0]);
        }
        return out;
    }

    void refreshAquasuite()
    {
        if (!aq_)
            return;
        const ModeInfo *m = currentMode();
        title_->setText(m ? m->label : QStringLiteral("—"));
        const bool own = own_->isChecked();
        const bool hasSource = m && !m->kind.isEmpty();
        sourceName_->setText(hasSource ? QStringLiteral("Data source: %1").arg(m->label) : QString());
        sourceName_->setVisible(hasSource);
        removeSource_->setVisible(hasSource);
        // The gear stays enabled: choosing a mode there also switches "Set here" on.
        addSource_->setEnabled(own);
        removeSource_->setEnabled(own);
        updateStrip(leds_);
        fillMenus();
    }

    const ModeInfo *currentMode() const
    {
        const QString name = mode_->currentData().toString();
        for (const ModeInfo &m : modes_)
            if (m.name == name)
                return &m;
        return nullptr;
    }
    int colorCount() const
    {
        const ModeInfo *m = currentMode();
        if (!m || m->maxColors == 0)
            return 0;
        return std::clamp(n_, std::max(m->minColors, 1), std::min(m->maxColors, 4));
    }

    // fitFarbwerkOptions shows a Farbwerk output's options the way aquasuite does for the mode
    // chosen here: the low-pass filter only in sensor modes, and no fading options in the
    // rotating modes. While CoolerControl sets the mode, all are shown. The options are kept
    // (and saved) either way; only what's shown changes.
    void fitFarbwerkOptions()
    {
        if (!fw_)
            return;
        const QString m = own_->isChecked() ? mode_->currentData().toString() : QString();
        const bool rotating = m == QLatin1String("rotating") || m == QLatin1String("sector");
        const bool sensor = m.isEmpty() || kind_ == QLatin1String("temp");
        for (QWidget *w : std::initializer_list<QWidget *>{filterLabel_, filter_})
            w->setVisible(sensor);
        fadeShown_ = !rotating;
        fading_->setVisible(fadeShown_);
        fadeEnabled(fading_->isChecked());
        // System Load has fixed colors (white idle, orange busy) and none of these options apply
        // to it yet (more options planned for 1.1).
        const bool load = mode_->currentData().toString() == QLatin1String("status"); // also when CoolerControl sets it
        fwOpts_->setEnabled(!load);
        fwOpts_->setToolTip(load ? QStringLiteral("Not used by System Load (white when idle, orange under GPU load)")
                                 : QString());
    }

    // fadeEnabled shows the fading speed and the brightness curve only while the fading effect is
    // on (and the mode has it), as aquasuite does.
    void fadeEnabled(bool on)
    {
        const bool show = on && fadeShown_;
        for (QWidget *w : std::initializer_list<QWidget *>{fadeSpeedLabel_, fadeSpeed_, curveTitle_, curve_})
            w->setVisible(show);
        fadeSpeed_->setEnabled(on);
        curve_->setEnabled(on && curveKnown_);
    }

    // fitCount sets up the color-count and color selectors for the current mode.
    void fitCount()
    {
        const ModeInfo *m = currentMode();
        const int lo = m ? std::max(m->minColors, 1) : 1, hi = m ? std::min(m->maxColors, 4) : 0;
        n_ = hi == 0 ? 0 : std::clamp(n_, lo, hi);
        const QSignalBlocker b(count_);
        count_->clear();
        for (int k = lo; k <= hi; k++)
            count_->addItem(QStringLiteral("%1 color%2").arg(k).arg(k > 1 ? QStringLiteral("s") : QString()), k);
        count_->setCurrentIndex(count_->findData(n_));
        sel_ = std::clamp(sel_, 0, std::max(n_ - 1, 0));
    }

    // The label of color i of n for the current mode.
    QString colorLabel(int i, int n) const
    {
        if (n < 2)
            return QStringLiteral("Color");
        if (kind_ == QLatin1String("temp") || kind_ == QLatin1String("blend")) {
            if (i == 0)
                return QStringLiteral("Color 1 (low)");
            if (i == n - 1)
                return QStringLiteral("Color %1 (high)").arg(n);
        }
        return QStringLiteral("Color %1").arg(i + 1);
    }

    void changed()
    {
        if (onChanged)
            onChanged();
    }

    void setSelected(const QColor &c)
    {
        if (fxLinked()) {
            setFxTargetColor(c.toRgb());
            refresh();
            return;
        }
        col_[sel_] = c.toRgb();
        refresh();
        changed();
    }

    // saveRangeEdits stores the range fields into the current kind's state.
    void saveRangeEdits()
    {
        if (kind_.isEmpty() || !ranges_.count(kind_) || showingRange_ != kind_)
            return;
        RangeState &st = ranges_[kind_];
        if (kind_ == QLatin1String("blend"))
            st.useDefault = rangeDefault_->isChecked();
        if (!st.useDefault) {
            st.from = from_->value();
            st.to = to_->value();
        }
    }

    // showRange puts the current kind's range into the range fields.
    void showRange()
    {
        const bool has = !kind_.isEmpty() && ranges_.count(kind_);
        rangeBox_->setVisible(has);
        showingRange_ = has ? kind_ : QString();
        if (!has)
            return;
        const RangeState &st = ranges_.at(kind_);
        const QSignalBlocker b1(from_), b2(to_), b3(rangeDefault_);
        const bool whole = kind_ == QLatin1String("sensor");
        const double max = kind_ == QLatin1String("temp") ? 300 : whole ? 65535 : 100000;
        for (auto *s : {from_, to_}) {
            s->setDecimals(whole ? 0 : 1);
            s->setRange(0, max);
        }
        updateUnit();
        rangeDefault_->setVisible(kind_ == QLatin1String("blend"));
        rangeDefault_->setChecked(st.useDefault);
        from_->setEnabled(!st.useDefault);
        to_->setEnabled(!st.useDefault);
        from_->setValue(st.from);
        to_->setValue(st.to);
        if (kind_ == QLatin1String("temp"))
            rangeHelp_->setText(QStringLiteral("Color 1 at From, color 2 at To."));
        else if (kind_ == QLatin1String("blend"))
            rangeHelp_->setText(QStringLiteral("The colors are spread evenly from From to To."));
        else
            rangeHelp_->setText(QStringLiteral("Stored on the device; whole numbers."));
        updateRangeBar();
    }

    QString source() const { return currentMode() ? currentMode()->source : QString(); }

    void updateUnit()
    {
        const QString unit = readings_.value(source()).toObject().value(QStringLiteral("unit")).toString();
        const QString suffix = unit.isEmpty() ? QString() : QStringLiteral(" ") + unit;
        for (auto *s : {from_, to_})
            if (s->suffix() != suffix)
                s->setSuffix(suffix);
    }

    void updateRangeBar()
    {
        if (showingRange_.isEmpty())
            return;
        const QJsonObject r = readings_.value(source()).toObject();
        std::optional<double> value;
        if (r.value(QStringLiteral("value")).isDouble())
            value = r.value(QStringLiteral("value")).toDouble();
        double from = from_->value(), to = to_->value();
        if (kind_ == QLatin1String("blend") && rangeDefault_->isChecked()) {
            from = r.value(QStringLiteral("from")).toDouble();
            to = r.value(QStringLiteral("to")).toDouble();
        }
        rangeBar_->setRange(from, to);
        rangeBar_->setReading(value, r.value(QStringLiteral("unit")).toString());
    }

    void refresh()
    {
        const bool own = own_->isChecked();
        const int n = colorCount();
        mode_->setEnabled(own);
        for (QWidget *w : std::initializer_list<QWidget *>{which_, count_, r_, g_, b_, hex_, wheel_, bright_, brightBar_, swatches_})
            w->setEnabled(own && (n > 0 || fxLinked()));
        count_->setVisible(count_->count() > 1);
        buildFxSettings(); // so the edited effect color (fxTarget_) belongs to this effect
        const bool linked = fxLinked();
        {
            const QSignalBlocker b(which_);
            which_->clear();
            if (linked) {
                which_->addItem(QStringLiteral("Editing: %1").arg(fxSwatchLabel_.value(fxTarget_)));
            } else {
                for (int i = 0; i < n; i++)
                    which_->addItem(colorLabel(i, n));
                which_->setCurrentIndex(sel_);
            }
            which_->setVisible(linked || n >= 2);
        }
        fitFarbwerkOptions();
        const QColor c = pickerColor();
        {
            const QSignalBlocker b1(r_), b2(g_), b3(b_), b4(bright_);
            r_->setValue(c.redF() * 100);
            g_->setValue(c.greenF() * 100);
            b_->setValue(c.blueF() * 100);
            bright_->setValue(c.valueF() * 100);
        }
        hex_->setText(c.name(QColor::HexRgb).toUpper().mid(1));
        brightBar_->setColor(c);
        std::vector<QColor> shown;
        if (linked)
            shown.push_back(c);
        else
            for (int i = 0; i < std::max(n, 1); i++)
                shown.push_back(col_[i]);
        wheel_->setHueUp(fw_ > 0);
        wheel_->setColors(shown, linked ? 0 : sel_);
        preview_->setStyleSheet(QStringLiteral("background: %1;").arg(n > 0 ? c.name() : QStringLiteral("transparent")));
        refreshSource();
        refreshAquasuite();
        updateStrip(modeStrip_);
        fitEffect();
    }

    // updateCcNote shows CoolerControl's mode and colors for this output while the window
    // sets it (CoolerControl's page keeps showing them, so the two can differ).
    void updateCcNote()
    {
        if (!ccNote_)
            return;
        const QString m = cc_.value(QStringLiteral("mode")).toString();
        if (!own_->isChecked() || m.isEmpty()) {
            ccNote_->hide();
            return;
        }
        QString label = m;
        for (const auto *list : {&modes_, &unavailable_})
            for (const ModeInfo &mi : *list)
                if (mi.name == m)
                    label = mi.label;
        QString sw;
        for (const QJsonValue &v : cc_.value(QStringLiteral("colors")).toArray()) {
            const QColor c(v.toString());
            if (c.isValid())
                sw += QStringLiteral(" <span style=\"color:%1\">&#9632;</span>").arg(c.name());
        }
        ccNote_->setText(QStringLiteral("<i>CoolerControl's setting (ignored): %1</i>%2").arg(label.toHtmlEscaped(), sw));
        ccNote_->show();
    }

    void refreshSource()
    {
        updateCcNote();
        const QString k = source();
        if (k.isEmpty()) {
            source_->setText(own_->isChecked() ? QString() : QStringLiteral("Mode and colors follow CoolerControl."));
            return;
        }
        const QJsonObject r = readings_.value(k).toObject();
        const QJsonValue v = r.value(QStringLiteral("value"));
        source_->setText(QStringLiteral("<b>Source:</b> %1: %2")
                             .arg(r.value(QStringLiteral("label")).toString(k),
                                  v.isDouble() ? QStringLiteral("%1 %2").arg(v.toDouble(), 0, 'f', 1).arg(r.value(QStringLiteral("unit")).toString())
                                               : QStringLiteral("no reading")));
    }

    QString key_;
    int fw_ = 0; // Farbwerk output number, 0 for other outputs
    std::vector<ModeInfo> modes_;
    QString kind_, showingRange_;
    std::map<QString, RangeState> ranges_;
    QColor col_[4] = {QColor(Qt::blue), QColor(Qt::red), QColor(Qt::green), QColor(Qt::white)};
    int n_ = 1, sel_ = 0;
    bool hasOptions_ = false;
    QJsonObject readings_;

    ToggleSwitch *own_ = nullptr, *fading_ = nullptr, *optimized_ = nullptr, *rangeDefault_ = nullptr;
    StepSlider *refresh_ = nullptr, *fadeSpeed_ = nullptr;
    FadeCurve *curve_ = nullptr;
    bool fadeShown_ = true; // the mode has the fading effect (not the rotating modes)
    QSpinBox *filter_ = nullptr;
    QLabel *filterLabel_ = nullptr, *fadeSpeedLabel_ = nullptr, *curveTitle_ = nullptr;
    bool curveKnown_ = false; // the plugin has sent the Farbwerk's fading curve
    bool optimizedKnown_ = false; // the Farbwerk's optimized colors value is known (or set here)
    QComboBox *mode_ = nullptr, *strip_ = nullptr, *copyFrom_ = nullptr, *which_ = nullptr, *count_ = nullptr;
    QDoubleSpinBox *r_ = nullptr, *g_ = nullptr, *b_ = nullptr, *bright_ = nullptr, *from_ = nullptr, *to_ = nullptr;
    QLineEdit *hex_ = nullptr;
    ColorWheel *wheel_ = nullptr;
    BrightnessBar *brightBar_ = nullptr;
    SwatchGrid *swatches_ = nullptr;
    QFrame *preview_ = nullptr;
    QLabel *source_ = nullptr, *rangeHelp_ = nullptr;
    QLabel *ccNote_ = nullptr; // CoolerControl's setting, while it's ignored (updateCcNote)
    QWidget *fwOpts_ = nullptr; // the Farbwerk options (filter, refresh speed, optimized colors, fading)
    QGroupBox *rangeBox_ = nullptr;
    RangeBar *rangeBar_ = nullptr;

    // aquasuite-style (RGBpx LED) parts
    bool d5_ = false;
    QString stripsKey_, brightKey_; // the settings keys of the Strips bar (d5_* or ls_*)
    bool stripsOwned_ = false;      // the LEAKSHIELD's Strips switch is set here (not just shown)     // a D5 Next output (pump ring or RGBpx LED)
    bool aq_ = false;     // aquasuite's RGBpx-page layout (the D5 Next's pump ring and RGBpx LED)
    bool strips_ = false; // with the Strips switch and overall brightness below (RGBpx LED)
    QLabel *title_ = nullptr, *sourceName_ = nullptr, *brightValue_ = nullptr;
    QToolButton *gear_ = nullptr, *addSource_ = nullptr, *removeSource_ = nullptr;
    EffectStrip *leds_ = nullptr, *modeStrip_ = nullptr;
    QPushButton *pickButton_ = nullptr;
    bool picker_ = false;
    std::vector<ModeInfo> unavailable_; // aquasuite modes aquapx can't offer (shown grayed out)
    static constexpr int kStripLeds = 30;
    QSlider *brightSlider_ = nullptr;
    QWidget *fxSettings_ = nullptr;       // the current effect's colors and sliders
    QString fxTarget_;                           // the effect color the picker edits ("list:<i>" / "key:<k>")
    QString fxTargetMode_;                       // the effect fxTarget_ belongs to
    std::map<QString, QPushButton *> fxSwatchBtn_; // the effect's color boxes, by target
    QHash<QString, QString> fxSwatchLabel_;      // their names ("Colors 2", "Background")
    QString fxBuiltFor_;                  // the effect fxSettings_ was built for
    QJsonObject fxValues_, fxColors_;    // slider values and colors as set ("effect" values / colors)
    QJsonObject fxSwitches_;              // on/off settings as set ("effect" switches)
    QStringList fxList_;
    QJsonObject cc_; // CoolerControl's last lighting for this output (setCoolerControl)
    QList<int> fxLimits_; // Color switch's limits as set ("effect" limits; empty: default)
    std::array<int, 2> fxRange_{0, 100}; // and the bar they lie on ("limit_range"), if fxRangeSet_
    bool fxRangeSet_ = false;                  // the color list as set ("effect" color_list; empty: default)
    std::map<QString, std::vector<QWidget *>> fxRows_; // each slider's row, by setting key
    QWidget *effectBox_ = nullptr;
    QLabel *effectNote_ = nullptr, *risingValue_ = nullptr, *fallingValue_ = nullptr;
    QSlider *rising_ = nullptr, *falling_ = nullptr;
    QToolButton *attToggle_ = nullptr;
    QWidget *attBox_ = nullptr;
    QComboBox *fxSource_ = nullptr;
    QPushButton *fxSourceBtn_ = nullptr; // the chosen source as a tile; opens openSourcePicker
    QLabel *fxSourceLabel_ = nullptr;
    QString fxSourceName_ = QStringLiteral("water"); // as loaded, until the list arrives
    std::vector<SourceInfo> sources_;
    BySource speedBy_, brightBy_;
    bool hasEffect_ = false; // effect settings were loaded or edited here (else aquasuite's are kept)
    ToggleSwitch *reverse_ = nullptr, *stripsOn_ = nullptr;
    QPushButton *brightReset_ = nullptr;
    bool brightOwned_ = false, loadingBright_ = false;
};
