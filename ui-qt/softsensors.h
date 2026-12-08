// SoftSensorPanel: what the plugin feeds a device's software sensors (the D5 Next's eight, the
// Farbwerk's four), chosen per sensor from the sources the plugin lists: CPU or GPU
// temperature, or any hwmon temperature ("soft_sources" from the settings socket). Saved as
// settings "soft_sensors": {"d5next": [ids...], "farbwerk": [...]} ("" = unset).
#pragma once

#include <QAbstractItemView>
#include <QComboBox>
#include <QGridLayout>
#include <QJsonArray>
#include <QJsonObject>
#include <QLabel>
#include <QVBoxLayout>
#include <QWidget>

#include <algorithm>
#include <functional>
#include <vector>

class SoftSensorPanel : public QWidget
{
public:
    std::function<void()> onChanged;

    // device: "d5next" or "farbwerk"; defaults: each sensor's source when the settings name
    // none (the plugin's SoftSensorDefaults).
    SoftSensorPanel(const QString &device, int count, const QStringList &defaults, const QString &intro,
                    QWidget *parent = nullptr)
        : QWidget(parent), device_(device), defaults_(defaults)
    {
        auto *outer = new QVBoxLayout(this);
        auto *text = new QLabel(intro);
        text->setWordWrap(true);
        outer->addWidget(text);
        auto *grid = new QGridLayout;
        grid->setColumnStretch(1, 1);
        grid->addWidget(header(QStringLiteral("Sensor")), 0, 0);
        grid->addWidget(header(QStringLiteral("Source")), 0, 1);
        grid->addWidget(header(QStringLiteral("Sent")), 0, 2);
        for (int i = 0; i < count; i++) {
            Row r;
            r.combo = new QComboBox;
            r.combo->setMinimumContentsLength(28);
            r.combo->setSizeAdjustPolicy(QComboBox::AdjustToMinimumContentsLengthWithIcon);
            r.sent = new QLabel(QStringLiteral("- - -"));
            r.sent->setMinimumWidth(110);
            grid->addWidget(new QLabel(QStringLiteral("Software sensor %1").arg(i + 1)), i + 1, 0);
            grid->addWidget(r.combo, i + 1, 1);
            grid->addWidget(r.sent, i + 1, 2);
            connect(r.combo, &QComboBox::activated, this, [this] {
                if (onChanged)
                    onChanged();
            });
            rows_.push_back(r);
        }
        outer->addLayout(grid);
        note_ = new QLabel;
        note_->setWordWrap(true);
        note_->setStyleSheet(QStringLiteral("font-style: italic;"));
        outer->addWidget(note_);
        outer->addStretch(1);
    }

    QString device() const { return device_; }

    // setSources fills the choices (keeping each sensor's selection) and the readings.
    void setSources(const QJsonArray &sources)
    {
        sources_ = sources;
        for (Row &r : rows_)
            fill(r, r.combo->currentData().toString());
    }

    void load(const QJsonObject &settings)
    {
        const QJsonArray ids = settings.value(QStringLiteral("soft_sensors")).toObject().value(device_).toArray();
        const bool set = settings.value(QStringLiteral("soft_sensors")).toObject().contains(device_);
        for (int i = 0; i < int(rows_.size()); i++) {
            QString id = set ? (i < ids.size() ? ids.at(i).toString() : QString()) : defaults_.value(i);
            fill(rows_[i], id);
        }
    }

    void collect(QJsonObject &out) const
    {
        QJsonObject soft = out.value(QStringLiteral("soft_sensors")).toObject();
        QJsonArray ids;
        for (const Row &r : rows_)
            ids.append(r.combo->currentData().toString());
        soft.insert(device_, ids);
        out.insert(QStringLiteral("soft_sensors"), soft);
    }

    // setFed shows what the plugin last sent (soft_fed[device]); loadOn: the Farbwerk's System
    // Load has sensor 3.
    void setFed(const QJsonObject &fed, bool loadOn)
    {
        const QJsonArray vs = fed.value(device_).toArray();
        for (int i = 0; i < int(rows_.size()); i++) {
            const QJsonValue v = vs.at(i);
            QString text = v.isDouble() ? QStringLiteral("%1 °C").arg(v.toDouble(), 0, 'f', 1) : QStringLiteral("- - -");
            if (device_ == QLatin1String("farbwerk") && i == 2 && loadOn)
                text = QStringLiteral("System Load (%1)").arg(v.isDouble() && v.toDouble() > 0 ? QStringLiteral("busy")
                                                                                                 : QStringLiteral("idle"));
            rows_[i].sent->setText(text);
        }
        if (device_ == QLatin1String("farbwerk") && loadOn)
            note_->setText(QStringLiteral("A Farbwerk output is in System Load, so software sensor 3 carries the load "
                                          "(0 idle / 100 busy) instead of its source until no output uses System Load."));
        else
            note_->setText(QString());
    }

    // refreshReadings updates the readings shown in the choices without changing them.
    void refreshReadings(const QJsonArray &sources)
    {
        sources_ = sources;
        for (Row &r : rows_)
            for (int k = 0; k < r.combo->count(); k++)
                r.combo->setItemText(k, itemText(r.combo->itemData(k).toString()));
    }

private:
    struct Row {
        QComboBox *combo = nullptr;
        QLabel *sent = nullptr;
    };

    static QLabel *header(const QString &t)
    {
        auto *l = new QLabel(t);
        QFont f = l->font();
        f.setBold(true);
        l->setFont(f);
        return l;
    }

    QJsonObject source(const QString &id) const
    {
        for (const QJsonValue &v : sources_)
            if (v.toObject().value(QStringLiteral("id")).toString() == id)
                return v.toObject();
        return {};
    }

    QString itemText(const QString &id) const
    {
        if (id.isEmpty())
            return QStringLiteral("None (unset)");
        const QJsonObject s = source(id);
        if (s.isEmpty())
            return QStringLiteral("%1 (not found)").arg(id);
        const QJsonValue v = s.value(QStringLiteral("value"));
        const QString label = s.value(QStringLiteral("label")).toString();
        return v.isDouble() ? QStringLiteral("%1 — %2 °C").arg(label).arg(v.toDouble(), 0, 'f', 1)
                            : QStringLiteral("%1 — no reading").arg(label);
    }

    void fill(Row &r, const QString &selected)
    {
        if (r.combo->view() && r.combo->view()->isVisible())
            return; // open: don't rebuild under the pointer
        r.combo->blockSignals(true);
        r.combo->clear();
        r.combo->addItem(itemText(QString()), QString());
        bool found = selected.isEmpty();
        for (const QJsonValue &v : sources_) {
            const QString id = v.toObject().value(QStringLiteral("id")).toString();
            r.combo->addItem(itemText(id), id);
            found = found || id == selected;
        }
        if (!found)
            r.combo->addItem(itemText(selected), selected); // a sensor that isn't there now
        r.combo->setCurrentIndex(std::max(0, r.combo->findData(selected)));
        r.combo->blockSignals(false);
    }

    QString device_;
    QStringList defaults_;
    QJsonArray sources_;
    std::vector<Row> rows_;
    QLabel *note_ = nullptr;
};
